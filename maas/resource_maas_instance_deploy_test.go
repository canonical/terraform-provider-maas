package maas

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestMachineDeployUserData(t *testing.T) {
	resource := resourceMAASInstance()

	for _, tc := range []struct {
		name      string
		regular   string
		writeOnly cty.Value
		want      string
	}{
		{"write-only", "", cty.StringVal("hello world"), "aGVsbG8gd29ybGQ="},
		{"write-only base64", "", cty.StringVal("aGVsbG8="), "aGVsbG8="},
		{"regular", "hello world", cty.NullVal(cty.String), "aGVsbG8gd29ybGQ="},
		{"omitted", "", cty.NullVal(cty.String), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := resource.Data(&terraform.InstanceState{
				Attributes: map[string]string{
					"deploy_params.#":           "1",
					"deploy_params.0.user_data": tc.regular,
				},
				RawConfig: cty.ObjectVal(map[string]cty.Value{
					"deploy_params": cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
						"user_data_wo": tc.writeOnly,
					})}),
				}),
			})
			params, diags := getMachineDeployParams(data)
			require.Empty(t, diags)
			require.Equal(t, tc.want, params.UserData)
		})
	}
}
