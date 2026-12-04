package maas_test

import (
	"fmt"
	"os"
	"strconv"
	"terraform-provider-maas/maas"
	"terraform-provider-maas/maas/testutils"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func testAccMAASNetworkInterfaceLink(machine string, cidr string, gateway string, ip string, macAddress string) string {
	return fmt.Sprintf(`
data "maas_machine" "machine" {
  hostname = "%s"
}

resource "maas_fabric" "test" {
  name = "tf-fabric-link"
}

data "maas_vlan" "default" {
  fabric = maas_fabric.test.id
  vlan   = 0
}

resource "maas_vlan" "test" {
  fabric = maas_fabric.test.id
  vid    = 20
}

resource "maas_network_interface_physical" "test" {
  machine     = data.maas_machine.machine.id
  mac_address = "%s"
  name        = "%s"
  vlan        = data.maas_vlan.default.id

  # When a physical interface is disconnected from a VLAN, MAAS automatically deletes the fabric
  # if the VLAN has no other interfaces or subnets attached. To prevent the fabric from being
  # deleted before the interface is disconnected, we add an explicit dependency on the subnet.
  # This ensures the subnet (and thus the fabric) remains until after the interface is
  # disconnected, allowing us to verify the disconnection without the fabric being removed
  # prematurely.
  # https://github.com/canonical/maas/commit/885021185340f740355faf13ad17b8fde5d8d285
  depends_on = [maas_subnet.test]
}

resource "maas_network_interface_vlan" "test" {
  name    = "%s"
  machine = data.maas_machine.machine.id
  fabric  = maas_fabric.test.id
  parent  = maas_network_interface_physical.test.name
  vlan    = maas_vlan.test.id
}

resource "maas_network_interface_bridge" "test" {
  machine = data.maas_machine.machine.id
  parent  = maas_network_interface_vlan.test.name
  vlan    = maas_vlan.test.id
  name    = "%s"
}

resource "maas_subnet" "test" {
  cidr       = "%s"
  fabric     = maas_fabric.test.id
  vlan       = maas_vlan.test.vid
  name       = "%s"
  gateway_ip = "%s"
}

resource "maas_network_interface_link" "test" {
  machine           = data.maas_machine.machine.id
  network_interface = maas_network_interface_bridge.test.id
  subnet            = maas_subnet.test.cidr
  mode              = "STATIC"
  ip_address        = "%s"
  default_gateway   = true
}
`, machine, macAddress, testutils.UniqueInterfaceName("tf-nic-eth-"), testutils.UniqueInterfaceName("tf-nic-vlan-"), testutils.UniqueInterfaceName("tf-nic-br-"), cidr, cidr, gateway, ip)
}

func testAccMAASNetworkInterfaceLinkDevice(macAddress string, randomName string, cidr string, gateway string, ip string) string {
	return fmt.Sprintf(`
resource "maas_device" "test" {
  hostname    = %q
  network_interfaces {
    mac_address = %q
  }
  depends_on = [maas_fabric.test]
}

resource "maas_fabric" "test" {
  name = %q
}

resource "maas_subnet" "test" {
  cidr       = %q
  name       = %q
  fabric     = maas_fabric.test.id
  gateway_ip = %q
}

resource "maas_network_interface_link" "first" {
  device            = maas_device.test.id
  network_interface = tolist(maas_device.test.network_interfaces)[0].id
  subnet            = maas_subnet.test.cidr
  mode              = "STATIC"
  ip_address        = %q
}
`, randomName, macAddress, randomName, cidr, cidr, gateway, ip)
}

func TestAccResourceMAASNetworkInterfaceLink_device(t *testing.T) {
	macAddress := testutils.RandomMAC()
	randomName := acctest.RandomWithPrefix("tf-test")
	cidr := testutils.GenerateRandomCIDR()
	gateway := testutils.GetNetworkPrefixFromCIDR(cidr) + ".1"
	ipAddress := testutils.GetNetworkPrefixFromCIDR(cidr) + ".42"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { testutils.PreCheck(t, nil) },
		ProviderFactories: testutils.TestAccProviderFactories,
		ErrorCheck:        func(err error) error { return err },
		CheckDestroy:      func(s *terraform.State) error { return nil },
		Steps: []resource.TestStep{
			{
				Config: testAccMAASNetworkInterfaceLinkDevice(macAddress, randomName, cidr, gateway, ipAddress),
				Check: resource.ComposeTestCheckFunc(
					testAccMAASNetworkInterfaceLinkCheckExists("maas_network_interface_link.first", "device"),
					resource.TestCheckResourceAttr("maas_network_interface_link.first", "ip_address", ipAddress),
					resource.TestCheckResourceAttr("maas_network_interface_link.first", "mode", "STATIC"),
					resource.TestCheckResourceAttr("maas_network_interface_link.first", "subnet", cidr),
					resource.TestCheckResourceAttrPair("maas_network_interface_link.first", "device", "maas_device.test", "id"),
				),
			},
		},
	})
}

func TestAccResourceMAASNetworkInterfaceLink_basic(t *testing.T) {
	machine := os.Getenv("TF_ACC_NETWORK_INTERFACE_MACHINE")
	cidr := "30.30.30.0/24"
	gateway := "30.30.30.1"
	macAddress := testutils.RandomMAC()

	checks := []resource.TestCheckFunc{
		testAccMAASNetworkInterfaceLinkCheckExists("maas_network_interface_link.test", "machine"),
		resource.TestCheckResourceAttr("maas_network_interface_link.test", "subnet", cidr),
		resource.TestCheckResourceAttr("maas_network_interface_link.test", "mode", "STATIC"),
		resource.TestCheckResourceAttr("maas_network_interface_link.test", "default_gateway", "true"),
		resource.TestCheckResourceAttrPair("maas_network_interface_link.test", "machine", "data.maas_machine.machine", "id"),
		resource.TestCheckResourceAttrPair("maas_network_interface_link.test", "network_interface", "maas_network_interface_bridge.test", "id"),
	}

	updatedConfig := testAccMAASNetworkInterfaceLink(machine, cidr, gateway, "30.30.30.3", macAddress)
	dualStackConfig := updatedConfig + `
resource "maas_subnet" "ipv6" {
  cidr   = "2001:db8:30:30::/64"
  fabric = maas_fabric.test.id
  vlan   = maas_vlan.test.vid
  name   = "tf-subnet-link-ipv6"
}

resource "maas_network_interface_link" "ipv6" {
  machine           = data.maas_machine.machine.id
  network_interface = maas_network_interface_bridge.test.id
  subnet            = maas_subnet.ipv6.cidr
  mode              = "AUTO"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:          func() { testutils.PreCheck(t, []string{"TF_ACC_NETWORK_INTERFACE_MACHINE"}) },
		ProviderFactories: testutils.TestAccProviderFactories,
		ErrorCheck:        func(err error) error { return err },
		CheckDestroy:      func(s *terraform.State) error { return nil },
		Steps: []resource.TestStep{
			{
				Config: testAccMAASNetworkInterfaceLink(machine, cidr, gateway, "30.30.30.2", macAddress),
				Check: resource.ComposeTestCheckFunc(
					append(checks, resource.TestCheckResourceAttr("maas_network_interface_link.test", "ip_address", "30.30.30.2"))...),
			},
			// Test update
			{
				Config: updatedConfig,
				Check: resource.ComposeTestCheckFunc(
					append(checks, resource.TestCheckResourceAttr("maas_network_interface_link.test", "ip_address", "30.30.30.3"))...),
			},
			{
				Config: dualStackConfig,
				Check: resource.ComposeTestCheckFunc(
					testAccMAASNetworkInterfaceLinkCheckExists("maas_network_interface_link.test", "machine"),
					testAccMAASNetworkInterfaceLinkCheckExists("maas_network_interface_link.ipv6", "machine"),
					resource.TestCheckResourceAttr("maas_network_interface_link.test", "ip_address", "30.30.30.3"),
				),
			},
			{
				Config: updatedConfig,
				Check:  testAccMAASNetworkInterfaceLinkCheckExists("maas_network_interface_link.test", "machine"),
			},
		},
	})
}

func testAccMAASNetworkInterfaceLinkCheckExists(rn string, nodeType string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[rn]
		if !ok {
			return fmt.Errorf("resource not found: %s\n %#v", rn, s.RootModule().Resources)
		}

		if rs.Primary.ID == "" {
			return fmt.Errorf("resource id not set")
		}

		conn := testutils.TestAccProvider.Meta().(*maas.ClientConfig).Client

		id, err := strconv.Atoi(rs.Primary.ID)
		if err != nil {
			return err
		}

		networkInterfaceID, err := strconv.Atoi(rs.Primary.Attributes["network_interface"])
		if err != nil {
			return err
		}

		gotNetworkInterface, err := conn.NetworkInterface.Get(rs.Primary.Attributes[nodeType], networkInterfaceID)
		if err != nil {
			return fmt.Errorf("error getting network interface: %s", err)
		}

		for _, link := range gotNetworkInterface.Links {
			if id == link.ID {
				return nil
			}
		}

		return fmt.Errorf("link with id: %v not found in the network interface links", id)
	}
}
