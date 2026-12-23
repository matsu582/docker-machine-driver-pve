package driver

import (
	"testing"

	"github.com/luthermonson/go-proxmox"
)

func TestFindPVEMachinesByName(t *testing.T) {
	tests := []struct {
		name    string
		members []proxmox.ClusterResource
		wantIDs []uint64
	}{
		{
			name: "single matching virtual machine",
			members: []proxmox.ClusterResource{
				{Type: "qemu", Name: "machine-a", VMID: 101},
				{Type: "qemu", Name: "machine-b", VMID: 102},
			},
			wantIDs: []uint64{101},
		},
		{
			name: "no matching virtual machine",
			members: []proxmox.ClusterResource{
				{Type: "qemu", Name: "machine-b", VMID: 102},
			},
		},
		{
			name: "ignores containers with the same name",
			members: []proxmox.ClusterResource{
				{Type: "lxc", Name: "machine-a", VMID: 101},
			},
		},
		{
			name: "returns duplicate names",
			members: []proxmox.ClusterResource{
				{Type: "qemu", Name: "machine-a", VMID: 101},
				{Type: "qemu", Name: "machine-a", VMID: 102},
			},
			wantIDs: []uint64{101, 102},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := findPVEMachinesByName(test.members, "machine-a")
			if len(got) != len(test.wantIDs) {
				t.Fatalf("findPVEMachinesByName() returned %d members, want %d", len(got), len(test.wantIDs))
			}

			for i, member := range got {
				if member.VMID != test.wantIDs[i] {
					t.Errorf("findPVEMachinesByName()[%d].VMID = %d, want %d", i, member.VMID, test.wantIDs[i])
				}
			}
		})
	}
}
