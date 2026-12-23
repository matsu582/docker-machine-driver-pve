package driver

import (
	"strings"
	"testing"

	"github.com/luthermonson/go-proxmox"
)

func TestSelectPVETargetNode(t *testing.T) {
	const mib = uint64(1024 * 1024)

	tests := []struct {
		name           string
		nodes          proxmox.ClusterResources
		requiredMemory uint64
		wantNode       string
		wantError      []string
	}{
		{
			name: "selects the node with the most free memory",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 7 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 2 * mib},
				{Type: "node", Status: "online", Node: "pve-03", MaxMem: 10 * mib, Mem: 5 * mib},
			},
			wantNode: "pve-02",
		},
		{
			name: "skips offline nodes",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "offline", Node: "pve-01", MaxMem: 100 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 9 * mib},
			},
			wantNode: "pve-02",
		},
		{
			name: "skips non-node resources",
			nodes: proxmox.ClusterResources{
				{Type: "storage", Status: "online", Node: "pve-01", MaxMem: 100 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 9 * mib},
			},
			wantNode: "pve-02",
		},
		{
			name: "breaks memory ties by lower CPU usage",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 5 * mib, CPU: 0.4},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 5 * mib, CPU: 0.2},
			},
			wantNode: "pve-02",
		},
		{
			name: "breaks CPU ties by node name",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 5 * mib, CPU: 0.2},
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 5 * mib, CPU: 0.2},
			},
			wantNode: "pve-01",
		},
		{
			name: "filters nodes by required memory",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 8 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 4 * mib},
			},
			requiredMemory: 5 * mib,
			wantNode:       "pve-02",
		},
		{
			name: "errors when no online node is available",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "offline", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Status: "online", Node: "pve-02", MaxMem: 10 * mib},
			},
			wantError: []string{"no online Proxmox VE node"},
		},
		{
			name: "errors when no node has enough memory",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 6 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 7 * mib},
			},
			requiredMemory: 5 * mib,
			wantError:      []string{"5 MiB", "pve-01", "4 MiB"},
		},
		{
			name: "prevents underflow when memory usage exceeds maximum",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 11 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 9 * mib},
			},
			wantNode: "pve-02",
		},
		{
			name: "accounts for unallocated memory reservations",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 16 * mib, Mem: 2 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 16 * mib, Mem: 4 * mib},
				{Type: "qemu", Status: "running", Node: "pve-01", MaxMem: 8 * mib, Mem: 2 * mib},
			},
			requiredMemory: mib,
			wantNode:       "pve-02",
		},
		{
			name: "required memory filtering uses reduced free memory",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 16 * mib, Mem: 4 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 16 * mib, Mem: 6 * mib},
				{Type: "qemu", Status: "running", Node: "pve-01", MaxMem: 8 * mib, Mem: 4 * mib},
			},
			requiredMemory: 11 * mib,
			wantError:      []string{"11 MiB", "pve-02", "10 MiB"},
		},
		{
			name: "ignores nodes without memory information",
			nodes: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01"},
			},
			wantError: []string{"no online Proxmox VE node"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotNode, err := selectPVETargetNode(test.nodes, test.requiredMemory, 0, "rancher-managed", "")
			if len(test.wantError) > 0 {
				if err == nil {
					t.Fatal("expected an error")
				}

				for _, want := range test.wantError {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not contain %q", err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if gotNode != test.wantNode {
				t.Errorf("selectPVETargetNode() = %q, want %q", gotNode, test.wantNode)
			}
		})
	}
}

func TestSelectPVETargetNodeWithCloneStorage(t *testing.T) {
	const mib = uint64(1024 * 1024)

	tests := []struct {
		name           string
		resources      proxmox.ClusterResources
		requiredMemory uint64
		requiredDisk   uint64
		wantNode       string
		wantError      []string
	}{
		{
			name: "prefers the only node with clone storage",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 6 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm"},
			},
			requiredMemory: 2 * mib,
			wantNode:       "pve-01",
		},
		{
			name: "chooses a lower-memory node with enough clone storage space",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib, Mem: 2 * mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm", MaxDisk: 100, Disk: 95},
				{Type: "storage", Status: "available", Node: "pve-02", Storage: "local-lvm", MaxDisk: 100, Disk: 40},
			},
			requiredMemory: mib,
			requiredDisk:   10,
			wantNode:       "pve-02",
		},
		{
			name: "errors when no clone storage has enough free space",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm", MaxDisk: 100, Disk: 90},
			},
			requiredDisk: 20,
			wantError:    []string{"local-lvm", "20 bytes"},
		},
		{
			name: "only checks availability when required disk is zero",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm", MaxDisk: 10, Disk: 20},
			},
			wantNode: "pve-01",
		},
		{
			name: "rejects clone storage disk usage above maximum",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm", MaxDisk: 10, Disk: 11},
			},
			requiredDisk: 1,
			wantError:    []string{"local-lvm", "1 bytes"},
		},
		{
			name: "rejects disabled clone storage",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Status: "disabled", Node: "pve-01", Storage: "local-lvm"},
			},
			wantError: []string{"local-lvm"},
		},
		{
			name: "rejects clone storage without availability status",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Node: "pve-01", Storage: "local-lvm"},
			},
			wantError: []string{"local-lvm"},
		},
		{
			name: "rejects clone storage available only on offline nodes",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "offline", Node: "pve-01", MaxMem: 10 * mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm"},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib},
			},
			wantError: []string{"local-lvm"},
		},
		{
			name: "reports memory limits among nodes with clone storage",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 10 * mib, Mem: 8 * mib},
				{Type: "node", Status: "online", Node: "pve-02", MaxMem: 10 * mib},
				{Type: "storage", Status: "available", Node: "pve-01", Storage: "local-lvm"},
			},
			requiredMemory: 5 * mib,
			wantError:      []string{"local-lvm", "pve-01", "2 MiB"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotNode, err := selectPVETargetNode(test.resources, test.requiredMemory, test.requiredDisk, "rancher-managed", "local-lvm")
			if len(test.wantError) > 0 {
				if err == nil {
					t.Fatal("expected an error")
				}

				for _, want := range test.wantError {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not contain %q", err, want)
					}
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if gotNode != test.wantNode {
				t.Errorf("selectPVETargetNode() = %q, want %q", gotNode, test.wantNode)
			}
		})
	}
}

func TestPVECloneStorage(t *testing.T) {
	tests := []struct {
		name         string
		cloneStorage string
		fullClone    bool
		want         string
	}{
		{name: "full clone uses configured storage", cloneStorage: "local-lvm", fullClone: true, want: "local-lvm"},
		{name: "linked clone ignores configured storage", cloneStorage: "local-lvm"},
		{name: "empty storage stays unset", fullClone: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			driver := &Driver{config: config{CloneStorage: test.cloneStorage, FullClone: test.fullClone}}
			if got := driver.pveCloneStorage(); got != test.want {
				t.Errorf("pveCloneStorage() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestPVENodeFreeMemoryCountsVMReservations(t *testing.T) {
	const mib = uint64(1024 * 1024)

	resources := proxmox.ClusterResources{
		{Type: "node", Status: "online", Node: "pve-01", MaxMem: 100 * mib, Mem: 10 * mib},
		{Type: "qemu", Status: "stopped", Node: "pve-01", Pool: "rancher-managed", MaxMem: 30 * mib, Mem: 5 * mib},
		{Type: "qemu", Status: "stopped", Node: "pve-01", Pool: "another-pool", MaxMem: 20 * mib, Mem: 5 * mib},
		{Type: "qemu", Status: "running", Node: "pve-01", Pool: "rancher-managed", Template: 1, MaxMem: 10 * mib},
		{Type: "lxc", Status: "running", Node: "pve-01", Pool: "another-pool", MaxMem: 15 * mib, Mem: 5 * mib},
	}

	freeMemory := pveNodeFreeMemory(resources, "rancher-managed", nil)
	if got, want := freeMemory["pve-01"], 55*mib; got != want {
		t.Errorf("pveNodeFreeMemory()[pve-01] = %d, want %d", got, want)
	}
}

func TestPVENodeFreeMemorySaturatesVMReservation(t *testing.T) {
	const mib = uint64(1024 * 1024)

	resources := proxmox.ClusterResources{
		{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib, Mem: 2 * mib},
		{Type: "qemu", Status: "running", Node: "pve-01", MaxMem: 4 * mib, Mem: 5 * mib},
	}

	freeMemory := pveNodeFreeMemory(resources, "rancher-managed", nil)
	if got, want := freeMemory["pve-01"], 18*mib; got != want {
		t.Errorf("pveNodeFreeMemory()[pve-01] = %d, want %d", got, want)
	}
}

func TestPVETargetNodeOvercommitted(t *testing.T) {
	const mib = uint64(1024 * 1024)

	tests := []struct {
		name      string
		resources proxmox.ClusterResources
		vmid      uint64
		nodeName  string
		want      bool
	}{
		{
			name: "counts lower VMID pool peers",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib},
				{Type: "qemu", Status: "stopped", Node: "pve-01", Pool: "rancher-managed", VMID: 10, MaxMem: 10 * mib},
			},
			vmid:     20,
			nodeName: "pve-01",
			want:     true,
		},
		{
			name: "counts higher VMID pool peers",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib},
				{Type: "qemu", Status: "stopped", Node: "pve-01", Pool: "rancher-managed", VMID: 30, MaxMem: 10 * mib},
			},
			vmid:     20,
			nodeName: "pve-01",
			want:     true,
		},
		{
			name: "excludes the current VM",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib},
				{Type: "qemu", Status: "stopped", Node: "pve-01", Pool: "rancher-managed", VMID: 20, MaxMem: 10 * mib},
			},
			vmid:     20,
			nodeName: "pve-01",
			want:     false,
		},
		{
			name: "counts running VMs outside the pool",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib},
				{Type: "qemu", Status: "running", Node: "pve-01", Pool: "another-pool", VMID: 10, MaxMem: 10 * mib},
			},
			vmid:     20,
			nodeName: "pve-01",
			want:     true,
		},
		{
			name: "does not count stopped VMs outside the pool",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib},
				{Type: "qemu", Status: "stopped", Node: "pve-01", Pool: "another-pool", VMID: 10, MaxMem: 10 * mib},
			},
			vmid:     20,
			nodeName: "pve-01",
			want:     false,
		},
		{
			name: "unknown node is not overcommitted",
			resources: proxmox.ClusterResources{
				{Type: "node", Status: "online", Node: "pve-01", MaxMem: 20 * mib},
			},
			vmid:     20,
			nodeName: "missing",
			want:     false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := pveTargetNodeOvercommitted(test.resources, 15*mib, "rancher-managed", test.nodeName, test.vmid)
			if got != test.want {
				t.Errorf("pveTargetNodeOvercommitted() = %t, want %t", got, test.want)
			}
		})
	}
}
