package maas

import (
	"reflect"
	"testing"

	"github.com/canonical/gomaasclient/entity"
)

func TestGetShortNetworkInterfaceMachineParameters(t *testing.T) {
	networkInterfaces := []entity.NetworkInterface{
		{
			ID:           25,
			Name:         "bond0.100",
			MACAddress:   "aa:bb:cc:00:00:01",
			Type:         "vlan",
			Enabled:      true,
			Parents:      []string{"bond0"},
			VLAN:         entity.VLAN{ID: 5003, VID: 100, Fabric: "fabric-0"},
			EffectiveMTU: 9000,
			Tags:         []string{"storage"},
			Links: []entity.NetworkInterfaceLink{
				{ID: 7, Mode: "static", IPAddress: "10.0.100.11", Subnet: entity.Subnet{ID: 3, CIDR: "10.0.100.0/24"}},
			},
		},
		{
			ID:           21,
			Name:         "eno1",
			MACAddress:   "aa:bb:cc:00:00:01",
			Type:         "physical",
			EffectiveMTU: 1500,
		},
	}

	got := getShortNetworkInterfaceMachineParameters(networkInterfaces)

	want := []map[string]any{
		{
			"id":          21,
			"name":        "eno1",
			"mac_address": "aa:bb:cc:00:00:01",
			"type":        "physical",
			"enabled":     false,
			"parents":     []string(nil),
			"vlan":        0,
			"vid":         0,
			"fabric":      "",
			"mtu":         1500,
			"tags":        []string(nil),
			"links":       []map[string]any{},
		},
		{
			"id":          25,
			"name":        "bond0.100",
			"mac_address": "aa:bb:cc:00:00:01",
			"type":        "vlan",
			"enabled":     true,
			"parents":     []string{"bond0"},
			"vlan":        5003,
			"vid":         100,
			"fabric":      "fabric-0",
			"mtu":         9000,
			"tags":        []string{"storage"},
			"links": []map[string]any{
				{"ip_address": "10.0.100.11", "mode": "static", "subnet_cidr": "10.0.100.0/24", "subnet_id": 3},
			},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("getShortNetworkInterfaceMachineParameters() =\n%#v\nwant\n%#v", got, want)
	}
}
