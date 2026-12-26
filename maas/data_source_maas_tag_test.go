package maas_test

import (
	"fmt"
	"terraform-provider-maas/maas"
	"testing"

	"github.com/canonical/gomaasclient/api"
	"github.com/canonical/gomaasclient/client"
	"github.com/canonical/gomaasclient/entity"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
)

type tagClient struct {
	api.Tag
	machines []entity.Machine
}

func (c *tagClient) GetMachines(name string) ([]entity.Machine, error) {
	if name != "web" {
		return nil, fmt.Errorf("unknown tag %q", name)
	}

	return c.machines, nil
}

func TestDataSourceMAASTag(t *testing.T) {
	source := maas.Provider().DataSourcesMap["maas_tag"]
	require.NotNil(t, source)

	tag := &tagClient{machines: []entity.Machine{
		{SystemID: "abc123", Hostname: "web01"},
		{SystemID: "def456", Hostname: "web02"},
	}}
	meta := &maas.ClientConfig{Client: &client.Client{Tag: tag}}
	data := schema.TestResourceDataRaw(t, source.Schema, map[string]any{"name": "web"})

	require.Empty(t, source.ReadContext(t.Context(), data, meta))
	require.Equal(t, "web", data.Id())
	require.Equal(t, map[string]any{"abc123": "web01", "def456": "web02"}, data.Get("machines"))

	tag.machines = nil

	require.Empty(t, source.ReadContext(t.Context(), data, meta))
	require.Empty(t, data.Get("machines"))

	missing := schema.TestResourceDataRaw(t, source.Schema, map[string]any{"name": "missing"})
	require.True(t, source.ReadContext(t.Context(), missing, meta).HasError())
}
