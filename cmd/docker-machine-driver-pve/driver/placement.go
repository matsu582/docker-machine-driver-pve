package driver

import (
	"context"
	"errors"
	"fmt"

	"github.com/luthermonson/go-proxmox"
	"github.com/rancher/machine/libmachine/log"
)

const (
	bytesPerMiB         = uint64(1024 * 1024)
	pveResourceTypeQEMU = "qemu"
)

var errPVEPlacementConflict = errors.New("proxmox VE placement conflict")

func isOnlinePVEMemoryNode(resource *proxmox.ClusterResource) bool {
	return resource != nil && resource.Type == "node" && resource.Status == "online" && resource.MaxMem > 0
}

func shouldCountPVEVMReservation(vm *proxmox.ClusterResource, poolName string, counts func(vm *proxmox.ClusterResource) bool) bool {
	if vm == nil || (vm.Type != pveResourceTypeQEMU && vm.Type != "lxc") || vm.Template != 0 {
		return false
	}

	if vm.Status != "running" && vm.Pool != poolName {
		return false
	}

	if counts != nil && !counts(vm) {
		return false
	}

	return true
}

func pveNodeFreeMemory(resources proxmox.ClusterResources, poolName string, counts func(vm *proxmox.ClusterResource) bool) map[string]uint64 {
	freeMemoryByNode := make(map[string]uint64)

	for _, resource := range resources {
		if !isOnlinePVEMemoryNode(resource) {
			continue
		}

		freeMemory := uint64(0)
		if resource.Mem < resource.MaxMem {
			freeMemory = resource.MaxMem - resource.Mem
		}

		freeMemoryByNode[resource.Node] = freeMemory
	}

	for _, vm := range resources {
		if !shouldCountPVEVMReservation(vm, poolName, counts) {
			continue
		}

		freeMemory, found := freeMemoryByNode[vm.Node]
		if !found || vm.MaxMem <= vm.Mem {
			continue
		}

		unusedReservation := vm.MaxMem - vm.Mem
		if unusedReservation >= freeMemory {
			freeMemoryByNode[vm.Node] = 0
		} else {
			freeMemoryByNode[vm.Node] = freeMemory - unusedReservation
		}
	}

	return freeMemoryByNode
}

func noPVETargetNodeError(bestNode *proxmox.ClusterResource, bestFreeMemory, requiredMemory, requiredDisk uint64, cloneStorage string) error {
	if bestNode == nil {
		if cloneStorage != "" {
			return fmt.Errorf("no online Proxmox VE node has clone storage '%s' available with at least %d bytes free", cloneStorage, requiredDisk)
		}

		return errors.New("no online Proxmox VE node with memory information is available")
	}

	if cloneStorage != "" {
		return fmt.Errorf("no online Proxmox VE node with clone storage '%s' has at least %d MiB free memory and %d bytes free disk space; best node '%s' has %d MiB free",
			cloneStorage, memoryMiBCeil(requiredMemory), requiredDisk, bestNode.Node, bestFreeMemory/bytesPerMiB)
	}

	return fmt.Errorf("no online Proxmox VE node has at least %d MiB free memory; best node '%s' has %d MiB free",
		memoryMiBCeil(requiredMemory), bestNode.Node, bestFreeMemory/bytesPerMiB)
}

func selectPVETargetNode(resources proxmox.ClusterResources, requiredMemory, requiredDisk uint64, poolName, cloneStorage string) (string, error) {
	var (
		bestNode       *proxmox.ClusterResource
		bestFreeMemory uint64
		targetNode     *proxmox.ClusterResource
		targetFree     uint64
	)

	freeMemoryByNode := pveNodeFreeMemory(resources, poolName, nil)

	for _, node := range resources {
		if !isOnlinePVEMemoryNode(node) {
			continue
		}

		if cloneStorage != "" && !pveNodeHasCloneStorage(resources, node.Node, cloneStorage, requiredDisk) {
			continue
		}

		freeMemory, found := freeMemoryByNode[node.Node]
		if !found {
			continue
		}

		if isBetterPVETargetNode(node, freeMemory, bestNode, bestFreeMemory) {
			bestNode = node
			bestFreeMemory = freeMemory
		}

		if freeMemory >= requiredMemory && isBetterPVETargetNode(node, freeMemory, targetNode, targetFree) {
			targetNode = node
			targetFree = freeMemory
		}
	}

	if targetNode == nil {
		return "", noPVETargetNodeError(bestNode, bestFreeMemory, requiredMemory, requiredDisk, cloneStorage)
	}

	return targetNode.Node, nil
}

func pveNodeHasCloneStorage(resources proxmox.ClusterResources, nodeName, storageName string, requiredDisk uint64) bool {
	for _, resource := range resources {
		if resource != nil &&
			resource.Type == "storage" &&
			resource.Storage == storageName &&
			resource.Node == nodeName &&
			resource.Status == "available" {
			if requiredDisk == 0 {
				return true
			}

			if resource.Disk > resource.MaxDisk || resource.MaxDisk-resource.Disk < requiredDisk {
				continue
			}

			return true
		}
	}

	return false
}

func (d *Driver) pveCloneStorage() string {
	if d.CloneStorage == "" {
		return ""
	}

	if !d.FullClone {
		log.Warnf("Proxmox VE clone storage '%s' is ignored for linked clones", d.CloneStorage)
		return ""
	}

	return d.CloneStorage
}

func pveTargetNodeOvercommitted(resources proxmox.ClusterResources, requiredMemory uint64, poolName, nodeName string, vmid uint64) bool {
	freeMemoryByNode := pveNodeFreeMemory(resources, poolName, func(vm *proxmox.ClusterResource) bool {
		return vm.VMID != vmid
	})

	freeMemory, found := freeMemoryByNode[nodeName]

	return found && freeMemory < requiredMemory
}

func (d *Driver) verifyPVEPlacement(ctx context.Context) error {
	if d.TargetNode != "" || !d.pvePlacementVerificationEnabled {
		return nil
	}

	vmid := *d.PVEMachineID
	if vmid < 0 {
		return nil
	}

	cluster, err := d.getPVEClient().Cluster(ctx)
	if err != nil {
		log.Warnf("Failed to recheck Proxmox VE placement for VMID='%d'; keeping the VM: %v", vmid, err)
		return nil
	}

	resources, err := cluster.Resources(ctx)
	if err != nil {
		log.Warnf("Failed to recheck Proxmox VE placement for VMID='%d'; keeping the VM: %v", vmid, err)
		return nil
	}

	if pveTargetNodeOvercommitted(resources, d.pveRequiredMemory, d.ResourcePoolName, d.pveTargetNode, uint64(vmid)) {
		log.Warnf("Proxmox VE node '%s' is overcommitted after configuring VMID='%d'", d.pveTargetNode, vmid)
		return fmt.Errorf("%w: Proxmox VE node '%s' is overcommitted for VMID='%d'", errPVEPlacementConflict, d.pveTargetNode, vmid)
	}

	return nil
}

func isBetterPVETargetNode(candidate *proxmox.ClusterResource, candidateFree uint64, current *proxmox.ClusterResource, currentFree uint64) bool {
	if current == nil {
		return true
	}

	if candidateFree != currentFree {
		return candidateFree > currentFree
	}

	if candidate.CPU != current.CPU {
		return candidate.CPU < current.CPU
	}

	return candidate.Node < current.Node
}

func memoryMiBCeil(memory uint64) uint64 {
	mib := memory / bytesPerMiB
	if memory%bytesPerMiB != 0 {
		mib++
	}

	return mib
}

func (d *Driver) resolvePVETargetNode(ctx context.Context, template *proxmox.VirtualMachine) (string, uint64, error) {
	var requiredMemory uint64

	switch {
	case d.Memory != nil && *d.Memory > 0:
		//nolint:gosec // Checked *d.Memory > 0 above.
		requiredMemory = uint64(*d.Memory) * bytesPerMiB
	case template.VirtualMachineConfig.Memory > 0:
		//nolint:gosec // Checked template.VirtualMachineConfig.Memory > 0 above.
		requiredMemory = uint64(template.VirtualMachineConfig.Memory) * bytesPerMiB
	}

	if d.TargetNode != "" {
		log.Infof("Using Proxmox VE node '%s' for machine '%s'", d.TargetNode, d.MachineName)
		return d.TargetNode, requiredMemory, nil
	}

	cloneStorage := d.pveCloneStorage()

	var requiredDisk uint64

	if cloneStorage != "" {
		requiredDisk = template.MaxDisk
	}

	cluster, err := d.getPVEClient().Cluster(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("failed to retrieve Proxmox VE cluster: %w", err)
	}

	resources, err := cluster.Resources(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("failed to retrieve Proxmox VE cluster resources: %w", err)
	}

	targetNode, err := selectPVETargetNode(resources, requiredMemory, requiredDisk, d.ResourcePoolName, cloneStorage)
	if err != nil {
		return "", 0, err
	}

	if cloneStorage == "" {
		log.Infof("Selected Proxmox VE node '%s' for machine '%s'", targetNode, d.MachineName)
	} else {
		log.Infof("Selected Proxmox VE node '%s' for machine '%s' with clone storage '%s' (template disk size %d bytes)",
			targetNode, d.MachineName, cloneStorage, requiredDisk)
	}

	return targetNode, requiredMemory, nil
}
