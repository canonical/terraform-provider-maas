package maas

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/canonical/gomaasclient/client"
	"github.com/canonical/gomaasclient/entity"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

func resourceMAASNetworkInterfaceLink() *schema.Resource {
	return &schema.Resource{
		Description:   "Provides a resource to manage network configuration on a network interface.",
		CreateContext: resourceNetworkInterfaceLinkCreate,
		ReadContext:   resourceNetworkInterfaceLinkRead,
		UpdateContext: resourceNetworkInterfaceLinkUpdate,
		DeleteContext: resourceNetworkInterfaceLinkDelete,

		Schema: map[string]*schema.Schema{
			"default_gateway": {
				Type:          schema.TypeBool,
				Optional:      true,
				Default:       false,
				ConflictsWith: []string{"device"},
				Description:   "Boolean value. When enabled, it sets the subnet gateway IP address as the default gateway for the machine the interface belongs to. This option can only be used with the `AUTO` and `STATIC` modes. Defaults to `false`.",
			},
			"device": {
				Type:         schema.TypeString,
				Optional:     true,
				ExactlyOneOf: []string{"machine", "device"},
				Description:  "The identifier (system ID, hostname, or FQDN) of the device with the network interface. Either `machine` or `device` must be provided.",
			},
			"ip_address": {
				Type:             schema.TypeString,
				Optional:         true,
				ForceNew:         true,
				Computed:         true,
				ValidateDiagFunc: validation.ToDiagFunc(validation.IsIPAddress),
				Description:      "Valid IP address (from the given subnet) to be configured on the network interface. Only used when `mode` is set to `STATIC`.",
			},
			"machine": {
				Type:         schema.TypeString,
				Optional:     true,
				ExactlyOneOf: []string{"machine", "device"},
				Description:  "The identifier (system ID, hostname, or FQDN) of the machine with the network interface. Either `machine` or `device` must be provided.",
			},
			"mode": {
				Type:             schema.TypeString,
				Optional:         true,
				ForceNew:         true,
				Default:          "AUTO",
				ValidateDiagFunc: validation.ToDiagFunc(validation.StringInSlice([]string{"AUTO", "DHCP", "STATIC", "LINK_UP"}, false)),
				Description:      "Connection mode to subnet. It defaults to `AUTO`. Valid options are:\n\t* `AUTO` - Random static IP address from the subnet.\n\t* `DHCP` - IP address from the DHCP on the given subnet.\n\t* `STATIC` - Use `ip_address` as static IP address.\n\t* `LINK_UP` - Bring the interface up only on the given subnet. No IP address will be assigned.",
			},
			"network_interface": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The identifier (MAC address, name, or ID) of the network interface.",
			},
			"subnet": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The identifier (CIDR or ID) of the subnet to be connected.",
			},
		},
	}
}

func resourceNetworkInterfaceLinkCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	config := meta.(*ClientConfig)
	client := config.Client

	systemID, err := getMachineOrDeviceSystemID(client, d)
	if err != nil {
		return diag.FromErr(err)
	}

	subnet, err := getSubnet(client, d.Get("subnet").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	// The API returns the whole interface after link_subnet. Serialize creates
	// so two resources adding the same type of link take distinct snapshots.
	config.networkInterfaceLinkMu.Lock()
	defer config.networkInterfaceLinkMu.Unlock()

	networkInterface, err := getNetworkInterface(client, systemID, d.Get("network_interface").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	link, err := createNetworkInterfaceLink(client, systemID, networkInterface, getNetworkInterfaceLinkParams(d, subnet.ID))
	if err != nil {
		return diag.FromErr(err)
	}

	// Save the resource id
	d.SetId(fmt.Sprintf("%v", link.ID))

	return resourceNetworkInterfaceLinkRead(ctx, d, meta)
}

func resourceNetworkInterfaceLinkRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	// Get params for the read operation
	linkID, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	systemID, err := getMachineOrDeviceSystemID(client, d)
	if err != nil {
		return unsetIfNotFoundError(d, err)
	}

	networkInterface, err := getNetworkInterface(client, systemID, d.Get("network_interface").(string))
	if err != nil {
		return unsetIfNotFoundError(d, err)
	}

	for _, link := range networkInterface.Links {
		if link.ID == linkID {
			return diag.FromErr(d.Set("ip_address", link.IPAddress))
		}
	}

	// The interface can still exist after this particular link was removed.
	d.SetId("")

	return nil
}

func resourceNetworkInterfaceLinkUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	// Get params for the update operation
	linkID, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	// Update only happens when default_gateway changes (the only non-ForceNew field).
	// Since default_gateway has ConflictsWith device, we know this must be a machine.
	machine, err := getMachine(client, d.Get("machine").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	if !isMachineInPermittedState(machine) {
		return diag.Errorf("machine is not in a permitted state for update")
	}

	systemID := machine.SystemID

	networkInterface, err := getNetworkInterface(client, systemID, d.Get("network_interface").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	// Clear existing default gateways before potentially setting a new one
	if _, err := client.Machine.ClearDefaultGateways(systemID); err != nil {
		return diag.FromErr(err)
	}

	if d.Get("default_gateway").(bool) {
		if _, err := client.NetworkInterface.SetDefaultGateway(systemID, networkInterface.ID, linkID); err != nil {
			return diag.FromErr(err)
		}
	}

	return resourceNetworkInterfaceLinkRead(ctx, d, meta)
}

func resourceNetworkInterfaceLinkDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	// Get params for the delete operation
	linkID, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	systemID, err := getMachineOrDeviceSystemID(client, d)
	if err != nil {
		return diag.FromErr(err)
	}

	networkInterface, err := getNetworkInterface(client, systemID, d.Get("network_interface").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	// Delete the network interface link
	if err := deleteNetworkInterfaceLink(client, systemID, networkInterface.ID, linkID); err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func getNetworkInterfaceLinkParams(d *schema.ResourceData, subnetID int) *entity.NetworkInterfaceLinkParams {
	return &entity.NetworkInterfaceLinkParams{
		Subnet:         subnetID,
		Mode:           d.Get("mode").(string),
		DefaultGateway: d.Get("default_gateway").(bool),
		IPAddress:      d.Get("ip_address").(string),
	}
}

func createNetworkInterfaceLink(client *client.Client, machineSystemID string, networkInterface *entity.NetworkInterface, params *entity.NetworkInterfaceLinkParams) (*entity.NetworkInterfaceLink, error) {
	existing := make(map[int]struct{}, len(networkInterface.Links))
	for _, link := range networkInterface.Links {
		existing[link.ID] = struct{}{}
	}

	updated, err := client.NetworkInterface.LinkSubnet(machineSystemID, networkInterface.ID, params)
	if err != nil {
		return nil, err
	}

	var created *entity.NetworkInterfaceLink

	for _, link := range updated.Links {
		if _, found := existing[link.ID]; found || link.ID <= 0 || link.Subnet.ID != params.Subnet || !strings.EqualFold(link.Mode, params.Mode) {
			continue
		}

		if params.Mode == "STATIC" && params.IPAddress != "" && !net.ParseIP(params.IPAddress).Equal(net.ParseIP(link.IPAddress)) {
			continue
		}

		if created != nil {
			return nil, fmt.Errorf("MAAS returned multiple new %s links for subnet %d on interface %d of %s", params.Mode, params.Subnet, networkInterface.ID, machineSystemID)
		}

		created = &link
	}

	if created == nil {
		return nil, fmt.Errorf("MAAS did not return the new %s link for subnet %d on interface %d of %s", params.Mode, params.Subnet, networkInterface.ID, machineSystemID)
	}

	return created, nil
}

func deleteNetworkInterfaceLink(client *client.Client, machineSystemID string, networkInterfaceID int, linkID int) error {
	_, err := client.NetworkInterface.UnlinkSubnet(machineSystemID, networkInterfaceID, linkID)
	return err
}
