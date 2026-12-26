package maas

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func dataSourceMAASTag() *schema.Resource {
	return &schema.Resource{
		Description: "Lists the machines with a given MAAS tag.",
		ReadContext: dataSourceTagRead,

		Schema: map[string]*schema.Schema{
			"machines": {
				Type:        schema.TypeMap,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Hostnames of machines with this tag, keyed by system ID.",
			},
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The name of the tag.",
			},
		},
	}
}

func dataSourceTagRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client
	name := d.Get("name").(string)

	machines, err := client.Tag.GetMachines(name)
	if err != nil {
		return diag.FromErr(err)
	}

	hostnames := make(map[string]string, len(machines))
	for _, machine := range machines {
		hostnames[machine.SystemID] = machine.Hostname
	}

	if err := d.Set("machines", hostnames); err != nil {
		return diag.FromErr(err)
	}

	d.SetId(name)

	return nil
}
