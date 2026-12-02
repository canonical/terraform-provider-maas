package maas

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/canonical/gomaasclient/client"
	"github.com/canonical/gomaasclient/entity"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func resourceMAASBlockDevice() *schema.Resource {
	return &schema.Resource{
		Description:   "Provides a resource to manage MAAS machines' block devices.",
		CreateContext: resourceBlockDeviceCreate,
		ReadContext:   resourceBlockDeviceRead,
		UpdateContext: resourceBlockDeviceUpdate,
		DeleteContext: resourceBlockDeviceDelete,
		Importer: &schema.ResourceImporter{
			StateContext: func(ctx context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
				idParts := strings.Split(d.Id(), ":")
				if len(idParts) != 2 || idParts[0] == "" || idParts[1] == "" {
					return nil, fmt.Errorf("unexpected format of ID (%q), expected MACHINE:BLOCK_DEVICE", d.Id())
				}

				client := meta.(*ClientConfig).Client

				machine, err := getMachine(client, idParts[0])
				if err != nil {
					return nil, err
				}

				blockDevice, err := getBlockDevice(client, machine.SystemID, idParts[1])
				if err != nil {
					return nil, err
				}

				tfState := map[string]any{
					"id":             fmt.Sprintf("%v", blockDevice.ID),
					"machine":        machine.SystemID,
					"name":           blockDevice.Name,
					"size_gigabytes": int(math.Round(float64(blockDevice.Size) / GigaBytes)),
					"block_size":     blockDevice.BlockSize,
				}
				if err := setTerraformState(d, tfState); err != nil {
					return nil, err
				}

				return []*schema.ResourceData{d}, nil
			},
		},
		UseJSONNumber: true,

		Schema: map[string]*schema.Schema{
			"block_size": {
				Type:        schema.TypeInt,
				Optional:    true,
				Default:     512,
				Description: "The block size of the block device. Defaults to `512`.",
			},
			"id_path": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"model", "serial"},
				AtLeastOneOf:  []string{"model", "id_path"},
				Description:   "Only used if `model` and `serial` cannot be provided. This should be a path that is fixed and doesn't change depending on the boot order or kernel version. This argument is computed if it's not given.",
			},
			"is_boot_device": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Boolean value indicating if the block device is set as the boot device.",
			},
			"machine": {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The machine identifier (system ID, hostname, or FQDN) that owns the block device.",
			},
			"model": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				RequiredWith:  []string{"serial"},
				ConflictsWith: []string{"id_path"},
				AtLeastOneOf:  []string{"model", "id_path"},
				Description:   "Model of the block device. Used in conjunction with `serial` argument. If multiple devices share the same model and serial, use `id_path` instead. Conflicts with `id_path`. This argument is computed if it's not given.",
			},
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The block device name.",
			},
			"partitions": {
				Type:        schema.TypeList,
				Optional:    true,
				Computed:    true,
				Description: "List of partition resources created for the new block device. Parameters defined below. This argument is processed in [attribute-as-blocks mode](https://www.terraform.io/docs/configuration/attr-as-blocks.html). And, it is computed if it's not given.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"bootable": {
							Type:        schema.TypeBool,
							Optional:    true,
							Description: "Boolean value indicating if the partition is set as bootable.",
						},
						"fs_type": {
							Type:        schema.TypeString,
							Optional:    true,
							Computed:    true,
							Description: "The file system type (e.g. `ext4`). If this is not set, the partition is unformatted.",
						},
						"id": {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "The ID of the partition.",
						},
						"label": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "The label assigned if the partition is formatted.",
						},
						"mount_options": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "The options used for the partition mount.",
						},
						"mount_point": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "The mount point used. If this is not set, the partition is not mounted. This is used only the partition is formatted.",
						},
						"path": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The path of the partition.",
						},
						"size_gigabytes": {
							Type:        schema.TypeInt,
							Required:    true,
							Description: "The partition size (given in GB).",
						},
						"tags": {
							Type:     schema.TypeSet,
							Optional: true,
							Elem: &schema.Schema{
								Type: schema.TypeString,
							},
							Description: "The tags assigned to the new block device partition.",
						},
					},
				},
			},
			"path": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Block device path.",
			},
			"serial": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				RequiredWith:  []string{"model"},
				ConflictsWith: []string{"id_path"},
				Description:   "Serial number of the block device. Used in conjunction with `model` argument. Conflicts with `id_path`. This argument is computed if it's not given.",
			},
			"size_gigabytes": {
				Type:        schema.TypeInt,
				Required:    true,
				Description: "The size of the block device (given in GB).",
			},
			"tags": {
				Type:     schema.TypeSet,
				Optional: true,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				Description: "A set of tag names assigned to the new block device. This argument is computed if it's not given.",
			},
			"uuid": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Block device UUID.",
			},
		},
	}
}

func resourceBlockDeviceCreate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	machine, err := getMachine(client, d.Get("machine").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	blockDevice, err := findBlockDeviceFromSchema(client, machine.SystemID, d)
	if err != nil {
		return diag.FromErr(err)
	}

	if blockDevice == nil {
		blockDevice, err = client.BlockDevices.Create(machine.SystemID, getBlockDeviceParams(d))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	d.SetId(fmt.Sprintf("%v", blockDevice.ID))

	return resourceBlockDeviceUpdate(ctx, d, meta)
}

func resourceBlockDeviceRead(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	id, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	machine, err := getMachine(client, d.Get("machine").(string))
	if err != nil {
		return unsetIfNotFoundError(d, err)
	}

	blockDevice, err := client.BlockDevice.Get(machine.SystemID, id)
	if err != nil {
		return unsetIfNotFoundError(d, err)
	}

	tfState := map[string]any{
		"partitions": getBlockDevicePartitionsTFState(blockDevice),
		"model":      blockDevice.Model,
		"serial":     blockDevice.Serial,
		"id_path":    blockDevice.IDPath,
		"tags":       blockDevice.Tags,
		"uuid":       blockDevice.UUID,
		"path":       blockDevice.Path,
	}
	if err := setTerraformState(d, tfState); err != nil {
		return diag.FromErr(err)
	}

	return nil
}

func resourceBlockDeviceUpdate(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	id, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	machine, err := getMachine(client, d.Get("machine").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	blockDevice, err := client.BlockDevice.Update(machine.SystemID, id, getBlockDeviceParams(d))
	if err != nil {
		return diag.FromErr(err)
	}

	if err := setBlockDeviceTags(client, d, blockDevice); err != nil {
		return diag.FromErr(err)
	}

	if p, ok := d.GetOk("is_boot_device"); ok && p.(bool) {
		if err := client.BlockDevice.SetBootDisk(machine.SystemID, blockDevice.ID); err != nil {
			return diag.FromErr(err)
		}
	}

	if err := updateBlockDevicePartitions(client, d, blockDevice); err != nil {
		return diag.FromErr(err)
	}

	return resourceBlockDeviceRead(ctx, d, meta)
}

func resourceBlockDeviceDelete(ctx context.Context, d *schema.ResourceData, meta any) diag.Diagnostics {
	client := meta.(*ClientConfig).Client

	id, err := strconv.Atoi(d.Id())
	if err != nil {
		return diag.FromErr(err)
	}

	machine, err := getMachine(client, d.Get("machine").(string))
	if err != nil {
		return diag.FromErr(err)
	}

	blockDevice, err := client.BlockDevice.Get(machine.SystemID, id)
	if err != nil {
		return diag.FromErr(err)
	}

	// We choose to delete the partitions and tags associated with a physical block device
	// rather than delete it because it makes more sense for a physical device with permanence
	// outside of Terraform. Virtual devices are expected to be entirely managed by Terraform.

	// Remove existing partitions
	for _, part := range blockDevice.Partitions {
		if err := client.BlockDevicePartition.Delete(blockDevice.SystemID, blockDevice.ID, part.ID); err != nil {
			return diag.FromErr(err)
		}
	}

	// Remove existing tags
	for _, tag := range blockDevice.Tags {
		_, err := client.BlockDevice.RemoveTag(machine.SystemID, blockDevice.ID, tag)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	return nil
}

func getBlockDeviceParams(d *schema.ResourceData) *entity.BlockDeviceParams {
	return &entity.BlockDeviceParams{
		Name:      d.Get("name").(string),
		Size:      int64(d.Get("size_gigabytes").(int)) * GigaBytes,
		BlockSize: d.Get("block_size").(int),
		Model:     d.Get("model").(string),
		Serial:    d.Get("serial").(string),
		IDPath:    d.Get("id_path").(string),
	}
}

// findBlockDeviceFromSchema searches for an existing block device on the machine using
// a priority hierarchy: id_path (highest), then model+serial pair, then name (lowest).
// A non-unique model+serial match returns an error before falling back to name.
func findBlockDeviceFromSchema(client *client.Client, machineID string, d *schema.ResourceData) (*entity.BlockDevice, error) {
	blockDevices, err := client.BlockDevices.Get(machineID)
	if err != nil {
		return nil, err
	}

	idPath := d.Get("id_path").(string)
	model := d.Get("model").(string)
	serial := d.Get("serial").(string)
	name := d.Get("name").(string)

	var (
		nameMatch        *entity.BlockDevice
		modelSerialMatch *entity.BlockDevice
	)

	modelSerialMatches := 0

	for i := range blockDevices {
		b := &blockDevices[i]

		if idPath != "" && (b.IDPath == idPath || b.Path == idPath) {
			return b, nil
		}

		if model != "" && serial != "" && b.Model == model && b.Serial == serial {
			modelSerialMatch = b
			modelSerialMatches++
		}

		if name != "" && b.Name == name {
			nameMatch = b
		}
	}

	if modelSerialMatches > 1 {
		return nil, fmt.Errorf("model and serial match %d block devices on machine %q (use id_path to select one)", modelSerialMatches, machineID)
	}

	if modelSerialMatch != nil {
		return modelSerialMatch, nil
	}

	return nameMatch, nil
}

func findBlockDevice(client *client.Client, machineID string, identifier string) (*entity.BlockDevice, error) {
	blockDevices, err := client.BlockDevices.Get(machineID)
	if err != nil {
		return nil, err
	}

	for _, b := range blockDevices {
		if fmt.Sprintf("%v", b.ID) == identifier || b.Name == identifier || b.IDPath == identifier || b.Path == identifier {
			return &b, nil
		}
	}

	return nil, err
}

func getBlockDevice(client *client.Client, machineID string, identifier string) (*entity.BlockDevice, error) {
	blockDevice, err := findBlockDevice(client, machineID, identifier)
	if err != nil {
		return nil, err
	}

	if blockDevice == nil {
		return nil, fmt.Errorf("block device (%s) was not found on machine (%s)", identifier, machineID)
	}

	return blockDevice, nil
}

func setBlockDeviceTags(client *client.Client, d *schema.ResourceData, blockDevice *entity.BlockDevice) error {
	p, ok := d.GetOk("tags")
	if !ok {
		return nil
	}

	tags := p.(*schema.Set).List()

	blockDevice, err := client.BlockDevice.Get(blockDevice.SystemID, blockDevice.ID)
	if err != nil {
		return err
	}
	// Remove existing tags
	for _, t := range blockDevice.Tags {
		if _, err = client.BlockDevice.RemoveTag(blockDevice.SystemID, blockDevice.ID, t); err != nil {
			return err
		}
	}
	// Add new tags
	for _, t := range tags {
		if _, err = client.BlockDevice.AddTag(blockDevice.SystemID, blockDevice.ID, t.(string)); err != nil {
			return err
		}
	}

	return nil
}

func getBlockDevicePartitionsTFState(blockDevice *entity.BlockDevice) []map[string]any {
	partitions := make([]map[string]any, len(blockDevice.Partitions))

	// Order by database ID since MAAS is returning the partitions in no particular order.
	// MAAS is always maintaining a continuous sequence of numbers for partition indexes.
	// Partition index is not exposed by the API, but database ID can also be used.
	// The ID sequence may not be continuous but if an intermediate partition is deleted,
	// the partitions with greater index are shifted so that there is no gap. As such,
	// the remaining partitions have only incremental database IDs, and it is safe to order them
	// by this field when their index is not known.
	//
	// Example of partition deletion
	//
	// before deletion
	// sda-part1 (index: 1, ID: 40), sda-part2 (index: 2, ID: 41), sda-part3 (index: 3, ID: 42)
	//
	// after deletion of sda-part2 with database ID 41
	// sda-part1 (index: 1, ID: 40), sda-part2 (index: 2, ID: 42)
	//
	// after creation of new sda-part3 with database ID 43
	// sda-part1 (index: 1, ID: 40), sda-part2 (index: 2, ID: 42), sda-part3 (index: 3, ID: 43)
	sort.Slice(blockDevice.Partitions, func(i, j int) bool {
		return blockDevice.Partitions[i].ID < blockDevice.Partitions[j].ID
	})

	for i, p := range blockDevice.Partitions {
		part := map[string]any{
			"size_gigabytes": int(math.Round(float64(p.Size) / GigaBytes)),
			"bootable":       p.Bootable,
			"tags":           p.Tags,
			"fs_type":        p.FileSystem.FSType,
			"id":             p.ID,
			"label":          p.FileSystem.Label,
			"mount_point":    p.FileSystem.MountPoint,
			"mount_options":  p.FileSystem.MountOptions,
			"path":           p.Path,
		}
		partitions[i] = part
	}

	return partitions
}

func updateBlockDevicePartitions(client *client.Client, d *schema.ResourceData, blockDevice *entity.BlockDevice) error {
	p, ok := d.GetOk("partitions")
	if !ok {
		return nil
	}
	// Remove existing partitions
	for _, part := range blockDevice.Partitions {
		if err := client.BlockDevicePartition.Delete(blockDevice.SystemID, blockDevice.ID, part.ID); err != nil {
			return err
		}
	}
	// Create new partitions given by the user
	partitions := p.([]any)
	for _, part := range partitions {
		partition := part.(map[string]any)
		partitionParams := entity.BlockDevicePartitionParams{
			Size:     int64(partition["size_gigabytes"].(int)) * GigaBytes,
			Bootable: partition["bootable"].(bool),
		}

		blockDevicePartition, err := client.BlockDevicePartitions.Create(blockDevice.SystemID, blockDevice.ID, &partitionParams)
		if err != nil {
			return err
		}

		tags := partition["tags"].(*schema.Set).List()
		for _, t := range tags {
			if _, err := client.BlockDevicePartition.AddTag(blockDevice.SystemID, blockDevice.ID, blockDevicePartition.ID, t.(string)); err != nil {
				return err
			}
		}

		if fsType := partition["fs_type"].(string); fsType != "" {
			label := partition["label"].(string)
			if _, err := client.BlockDevicePartition.Format(blockDevice.SystemID, blockDevice.ID, blockDevicePartition.ID, fsType, label); err != nil {
				return err
			}

			if mountPoint := partition["mount_point"].(string); mountPoint != "" {
				mountOptions := partition["mount_options"].(string)
				if _, err := client.BlockDevicePartition.Mount(blockDevice.SystemID, blockDevice.ID, blockDevicePartition.ID, mountPoint, mountOptions); err != nil {
					return err
				}
			}
		}
	}

	return nil
}
