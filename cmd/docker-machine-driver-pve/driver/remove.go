package driver

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/luthermonson/go-proxmox"
	"github.com/rancher/machine/libmachine/log"
)

func findPVEMachinesByName(members []proxmox.ClusterResource, name string) []proxmox.ClusterResource {
	matches := make([]proxmox.ClusterResource, 0)

	for _, member := range members {
		if member.Type == pveResourceTypeQEMU && member.Name == name {
			matches = append(matches, member)
		}
	}

	return matches
}

func (d *Driver) removePVEMachineByName(ctx context.Context) error {
	resourcePool, err := d.getCurrentPVEResourcePool(ctx)
	if err != nil {
		return fmt.Errorf("failed to retrieve Proxmox VE resource pool: %w", err)
	}

	matches := findPVEMachinesByName(resourcePool.Members, d.MachineName)
	switch len(matches) {
	case 0:
		log.Warnf("No Proxmox VE virtual machine named '%s' in resource pool name='%s'; nothing to remove", d.MachineName, d.ResourcePoolName)
		return nil
	case 1:
	default:
		vmIDs := make([]uint64, len(matches))
		for i, member := range matches {
			vmIDs[i] = member.VMID
		}

		sort.Slice(vmIDs, func(i, j int) bool { return vmIDs[i] < vmIDs[j] })

		return fmt.Errorf("ambiguous Proxmox VE virtual machine name='%s' in resource pool name='%s': matched VMIDs=%v", d.MachineName, d.ResourcePoolName, vmIDs)
	}

	member := matches[0]
	if member.VMID > math.MaxInt {
		return fmt.Errorf("proxmox VE VMID '%d' exceeds the supported integer range", member.VMID)
	}

	vm, err := d.getPVEVirtualMachineOnNode(ctx, int(member.VMID), member.Node)
	if err != nil {
		return fmt.Errorf("failed to retrieve Proxmox VE virtual machine ID='%d' on node name='%s': %w", member.VMID, member.Node, err)
	}

	if vm.VirtualMachineConfig == nil {
		return fmt.Errorf("failed to retrieve configuration for Proxmox VE virtual machine ID='%d' on node name='%s'", member.VMID, member.Node)
	}

	if vm.VirtualMachineConfig.Template == 1 {
		return fmt.Errorf("refusing to remove Proxmox VE template ID='%d' on node name='%s'", member.VMID, member.Node)
	}

	log.Infof("Removing Proxmox VE virtual machine ID='%d' on node name='%s' by name='%s'", member.VMID, member.Node, d.MachineName)

	if vm.IsRunning() {
		task, err := vm.Stop(ctx)
		if err != nil {
			return fmt.Errorf("failed to stop Proxmox VE virtual machine ID='%d' on node name='%s': %w", member.VMID, member.Node, err)
		}

		if err := d.waitForPVETaskToSucceed(ctx, task); err != nil {
			return fmt.Errorf("failed waiting for Proxmox VE virtual machine ID='%d' on node name='%s' to stop: %w", member.VMID, member.Node, err)
		}
	}

	task, err := vm.Delete(ctx)
	if err != nil {
		return fmt.Errorf("failed to remove Proxmox VE virtual machine ID='%d' on node name='%s': %w", member.VMID, member.Node, err)
	}

	if err := d.waitForPVETaskToSucceed(ctx, task); err != nil {
		return fmt.Errorf("failed waiting for Proxmox VE virtual machine ID='%d' on node name='%s' to be removed: %w", member.VMID, member.Node, err)
	}

	return nil
}
