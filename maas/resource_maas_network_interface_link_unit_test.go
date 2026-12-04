package maas

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/canonical/gomaasclient/client"
	"github.com/canonical/gomaasclient/entity"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
)

func TestNetworkInterfaceLinkLifecyclePreservesOtherSubnets(t *testing.T) {
	const (
		systemID      = "test-machine"
		interfaceID   = 10
		interfaceList = "/MAAS/api/2.0/nodes/" + systemID + "/interfaces/"
		interfacePath = interfaceList + "10/"
	)

	ipv4 := entity.Subnet{ID: 20, CIDR: "192.0.2.0/24"}
	ipv6 := entity.Subnet{ID: 21, CIDR: "2001:db8::/64"}
	subnets := map[int]entity.Subnet{ipv4.ID: ipv4, ipv6.ID: ipv6}
	links := []entity.NetworkInterfaceLink{{ID: 30, Mode: "link_up"}}
	nextID := 31

	var mu sync.Mutex

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		var response any

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/MAAS/api/2.0/machines/"+systemID+"/":
			response = entity.Machine{SystemID: systemID}
		case r.Method == http.MethodGet && r.URL.Path == "/MAAS/api/2.0/subnets/":
			response = []entity.Subnet{ipv4, ipv6}
		case r.Method == http.MethodGet && r.URL.Path == interfaceList:
			response = []entity.NetworkInterface{{ID: interfaceID, Links: links}}
		case r.Method == http.MethodGet && r.URL.Path == interfacePath:
			response = entity.NetworkInterface{ID: interfaceID, Links: links}
		case r.Method == http.MethodPost && r.URL.Path == interfacePath:
			op := r.URL.Query().Get("op")
			if op == "" {
				op = r.FormValue("op")
			}

			switch op {
			case "link_subnet":
				subnetID, err := strconv.Atoi(r.FormValue("subnet"))
				if err != nil || subnets[subnetID].ID == 0 || r.FormValue("mode") != "AUTO" {
					http.Error(w, "invalid subnet or mode", http.StatusBadRequest)
					return
				}
				// MAAS itself removes a LINK_UP placeholder when an AUTO link is added.
				links = slices.DeleteFunc(links, func(link entity.NetworkInterfaceLink) bool {
					return link.Mode == "link_up"
				})
				links = append(links, entity.NetworkInterfaceLink{
					ID: nextID, Mode: "auto", Subnet: subnets[subnetID],
				})
				nextID++
			case "unlink_subnet":
				id, err := strconv.Atoi(r.FormValue("id"))
				if err != nil {
					http.Error(w, "invalid link ID", http.StatusBadRequest)
					return
				}

				links = slices.DeleteFunc(links, func(link entity.NetworkInterfaceLink) bool {
					return link.ID == id
				})
			default:
				http.Error(w, "unexpected interface operation", http.StatusBadRequest)
				return
			}

			response = entity.NetworkInterface{ID: interfaceID, Links: links}
		default:
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("encode MAAS response: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	apiClient, err := client.GetClient(server.URL+"/MAAS", "consumer:token:secret", "2.0")
	require.NoError(t, err)

	meta := &ClientConfig{Client: apiClient}
	resource := resourceMAASNetworkInterfaceLink()
	newLink := func(subnet string) *schema.ResourceData {
		return schema.TestResourceDataRaw(t, resource.Schema, map[string]any{
			"machine": systemID, "network_interface": strconv.Itoa(interfaceID), "subnet": subnet, "mode": "AUTO",
		})
	}

	v4, v6 := newLink(ipv4.CIDR), newLink(strconv.Itoa(ipv6.ID))
	for _, data := range []*schema.ResourceData{v4, v6} {
		diags := resource.CreateContext(t.Context(), data, meta)
		require.False(t, diags.HasError(), "%v", diags)
	}

	require.Equal(t, "31", v4.Id())
	require.Equal(t, "32", v6.Id())

	diags := resource.ReadContext(t.Context(), v4, meta)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "31", v4.Id())

	diags = resource.DeleteContext(t.Context(), v6, meta)
	require.False(t, diags.HasError(), "%v", diags)

	current, err := apiClient.NetworkInterface.Get(systemID, interfaceID)
	require.NoError(t, err)
	require.Equal(t, []entity.NetworkInterfaceLink{{ID: 31, Mode: "auto", Subnet: ipv4}}, current.Links)

	// Refreshing old state after out-of-band removal must let Terraform
	// recreate this link without changing the other subnet link.
	diags = resource.ReadContext(t.Context(), v6, meta)
	require.False(t, diags.HasError(), "%v", diags)
	require.Empty(t, v6.Id())
}

func TestCreateNetworkInterfaceLinkIdentifiesNewLink(t *testing.T) {
	subnet := entity.Subnet{ID: 21}
	existing := entity.NetworkInterfaceLink{ID: 30, Mode: "static", Subnet: subnet, IPAddress: "2001:db8::1"}
	created := entity.NetworkInterfaceLink{ID: 31, Mode: "static", Subnet: subnet, IPAddress: "2001:db8::2"}

	for _, tc := range []struct {
		name  string
		links []entity.NetworkInterfaceLink
		err   string
	}{
		{
			name: "find newly created static link with normalized IP",
			links: []entity.NetworkInterfaceLink{
				{ID: 32, Mode: "static", Subnet: subnet, IPAddress: "2001:db8::3"},
				existing, created,
			},
		},
		{
			name:  "do not adopt a preexisting link",
			links: []entity.NetworkInterfaceLink{existing},
			err:   "did not return the new STATIC link",
		},
		{
			name: "reject multiple matching IDs",
			links: []entity.NetworkInterfaceLink{
				existing, created, {ID: 32, Mode: "static", Subnet: subnet, IPAddress: "2001:db8::2"},
			},
			err: "returned multiple new STATIC links",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")

				if err := json.NewEncoder(w).Encode(entity.NetworkInterface{ID: 10, Links: tc.links}); err != nil {
					t.Errorf("encode MAAS response: %v", err)
				}
			}))
			t.Cleanup(server.Close)

			apiClient, err := client.GetClient(server.URL+"/MAAS", "consumer:token:secret", "2.0")
			require.NoError(t, err)

			got, err := createNetworkInterfaceLink(apiClient, "test-machine",
				&entity.NetworkInterface{ID: 10, Links: []entity.NetworkInterfaceLink{existing}},
				&entity.NetworkInterfaceLinkParams{Subnet: subnet.ID, Mode: "STATIC", IPAddress: "2001:0db8:0:0::2"},
			)
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				require.Nil(t, got)

				return
			}

			require.NoError(t, err)
			require.Equal(t, &created, got)
		})
	}
}
