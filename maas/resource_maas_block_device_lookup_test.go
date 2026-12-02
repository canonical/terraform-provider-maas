package maas

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/canonical/gomaasclient/client"
	"github.com/canonical/gomaasclient/entity"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
)

func TestFindBlockDeviceFromSchema(t *testing.T) {
	const (
		machineID        = "machine-1"
		secondIDPath     = "/dev/disk/by-id/nvme-eui.0000000000000002"
		machinePath      = "/MAAS/api/2.0/machines/" + machineID + "/"
		blockDevicesPath = "/MAAS/api/2.0/nodes/" + machineID + "/blockdevices/"
		ambiguousMatch   = `model and serial match 2 block devices on machine "machine-1" (use id_path to select one)`
	)

	devices := []entity.BlockDevice{
		{ID: 1, Name: "nvme0n1", Model: "nvme", Serial: "shared", IDPath: "/dev/disk/by-id/nvme-eui.0000000000000001"},
		{ID: 2, Name: "nvme0n2", Model: "nvme", Serial: "shared", IDPath: secondIDPath, Path: "/dev/nvme0n2", ResourceURI: blockDevicesPath + "2/"},
		{ID: 3, Name: "nvme1n1", Model: "nvme", Serial: "unique"},
	}

	var updates atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response any

		switch {
		case r.Method == http.MethodGet && r.URL.Path == machinePath:
			response = entity.Machine{SystemID: machineID, ResourceURI: machinePath}
		case r.Method == http.MethodGet && r.URL.Path == blockDevicesPath:
			response = devices
		case r.Method == http.MethodGet && r.URL.Path == blockDevicesPath+"2/":
			response = devices[1]
		case r.Method == http.MethodPut && r.URL.Path == blockDevicesPath+"2/":
			updates.Add(1)

			response = devices[1]
		default:
			t.Errorf("unexpected MAAS request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)

			return
		}

		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Errorf("encode MAAS response: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	maasClient, err := client.GetClient(server.URL+"/MAAS", "consumer:token:secret", "2.0")
	require.NoError(t, err)

	tests := []struct {
		name    string
		config  map[string]any
		wantID  int
		wantErr string
	}{
		{
			name:    "ambiguous model and serial",
			config:  map[string]any{"name": "nvme0n1", "model": "nvme", "serial": "shared"},
			wantErr: ambiguousMatch,
		},
		{
			name:   "explicit id_path picks the second namespace",
			config: map[string]any{"name": "nvme0n1", "id_path": secondIDPath},
			wantID: 2,
		},
		{
			name:   "explicit device path still matches",
			config: map[string]any{"name": "nvme0n1", "id_path": "/dev/nvme0n2"},
			wantID: 2,
		},
		{
			name:   "unique model and serial",
			config: map[string]any{"name": "nvme0n1", "model": "nvme", "serial": "unique"},
			wantID: 3,
		},
		{
			name:   "fallback by name",
			config: map[string]any{"name": "nvme0n1", "model": "other", "serial": "other"},
			wantID: 1,
		},
		{
			name:   "no matching device",
			config: map[string]any{"name": "new-device", "id_path": "/dev/new-device"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, resourceMAASBlockDevice().Schema, tt.config)

			got, err := findBlockDeviceFromSchema(maasClient, machineID, d)
			if tt.wantErr != "" {
				require.Nil(t, got, "must not select a device when the match is ambiguous")
				require.EqualError(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)

			if tt.wantID == 0 {
				require.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			require.Equal(t, tt.wantID, got.ID)
		})
	}

	t.Run("create rejects an ambiguous match before updating a device", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, resourceMAASBlockDevice().Schema, map[string]any{
			"machine": machineID, "name": "data", "size_gigabytes": 10, "model": "nvme", "serial": "shared",
		})
		diags := resourceBlockDeviceCreate(t.Context(), d, &ClientConfig{Client: maasClient})
		require.True(t, diags.HasError(), "%v", diags)
		require.Len(t, diags, 1)
		require.Equal(t, ambiguousMatch, diags[0].Summary)
		require.Empty(t, d.Id())
		require.Zero(t, updates.Load())
	})

	t.Run("create updates only the explicitly selected namespace", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, resourceMAASBlockDevice().Schema, map[string]any{
			"machine": machineID, "name": "data", "size_gigabytes": 10, "id_path": secondIDPath,
		})
		diags := resourceBlockDeviceCreate(t.Context(), d, &ClientConfig{Client: maasClient})
		require.Empty(t, diags)
		require.Equal(t, "2", d.Id())
		require.EqualValues(t, 1, updates.Load())
	})
}
