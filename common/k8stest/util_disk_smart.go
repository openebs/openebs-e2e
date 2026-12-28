package k8stest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openebs/openebs-e2e/common"
	"github.com/openebs/openebs-e2e/common/e2e_agent"

	metaV1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// lsblkDevice is the subset of `lsblk --json` fields needed to classify a
// node's disks by transport for the SMART feature's BDDs ("a real
// kernel-attached NVMe/SATA/SAS disk").
type lsblkDevice struct {
	Name     string        `json:"name"`
	Type     string        `json:"type"`
	Tran     string        `json:"tran"`
	Children []lsblkDevice `json:"children,omitempty"`
}

type lsblkOutput struct {
	BlockDevices []lsblkDevice `json:"blockdevices"`
}

// FindKernelDiskByTransport returns the first whole-disk block device on
// nodeName whose transport matches (lsblk TRAN column, e.g. "nvme", "sata",
// "sas"), as a "/dev/<name>" path.
func FindKernelDiskByTransport(nodeName string, transport string) (string, error) {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return "", err
	}

	raw, err := e2e_agent.Lsblk(*nodeIP)
	if err != nil {
		return "", fmt.Errorf("failed to lsblk node %s: %v", nodeName, err)
	}

	var out lsblkOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return "", fmt.Errorf("failed to unmarshal lsblk output from node %s: %v, output: %s", nodeName, err, raw)
	}

	for _, dev := range out.BlockDevices {
		if dev.Type == "disk" && dev.Tran == transport {
			return fmt.Sprintf("/dev/%s", dev.Name), nil
		}
	}
	return "", fmt.Errorf("no %s-transport disk found on node %s", transport, nodeName)
}

// lastNonEmptyLine returns the last non-blank line of s: the e2e-agent
// handlers that call this echo the created device's devlink as the final
// line, but may have preceded it with diagnostic noise (e.g. dd's
// transfer-rate summary on stderr).
func lastNonEmptyLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// CreateVirtualSasDisk loads the scsi_debug kernel module on nodeName to
// create a software-emulated SAS/SCSI disk and returns its device path.
// smart_status is hardcoded "passed" by the driver, so this can't produce a
// failed/absent SMART verdict. Only one such disk per node at a time; pair
// with DeleteVirtualSasDisk.
func CreateVirtualSasDisk(nodeName string, sizeMB int) (string, error) {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return "", err
	}

	raw, err := e2e_agent.CreateScsiDebugDisk(*nodeIP, sizeMB)
	if err != nil {
		return "", fmt.Errorf("failed to create scsi_debug disk on node %s: %v, output: %s", nodeName, err, raw)
	}
	device := lastNonEmptyLine(raw)
	if device == "" {
		return "", fmt.Errorf("scsi_debug disk created on node %s but no device path returned, output: %s", nodeName, raw)
	}
	return device, nil
}

// DeleteVirtualSasDisk unloads the scsi_debug kernel module on nodeName,
// removing the virtual disk created by CreateVirtualSasDisk.
func DeleteVirtualSasDisk(nodeName string) error {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return err
	}
	if _, err := e2e_agent.DeleteScsiDebugDisk(*nodeIP); err != nil {
		return fmt.Errorf("failed to delete scsi_debug disk on node %s: %v", nodeName, err)
	}
	return nil
}

// VirtualNvmeDiskOpts are the optional identity overrides for
// CreateVirtualNvmeDisk; the zero value uses the nvmet driver's defaults.
type VirtualNvmeDiskOpts struct {
	Model  string
	Serial string
}

// CreateVirtualNvmeDisk sets up an NVMe-oF loopback target (nvmet+nvme-loop)
// on nodeName and returns the resulting device path. subsysName doubles as
// the NVMe subsystem NQN and must be unique per concurrently-active virtual
// disk on the node; pair with DeleteVirtualNvmeDisk using the same
// subsysName, even on error, since the setup script can leave partial state.
func CreateVirtualNvmeDisk(nodeName string, subsysName string, sizeMB int, opts VirtualNvmeDiskOpts) (string, error) {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return "", err
	}

	req := e2e_agent.NvmeLoopDiskRequest{
		SubsysName: subsysName,
		SizeMB:     sizeMB,
		Model:      opts.Model,
		Serial:     opts.Serial,
	}
	raw, err := e2e_agent.CreateNvmeLoopDisk(*nodeIP, req)
	if err != nil {
		return "", fmt.Errorf("failed to create nvme-loop disk %q on node %s: %v, output: %s", subsysName, nodeName, err, raw)
	}
	device := lastNonEmptyLine(raw)
	if device == "" {
		return "", fmt.Errorf("nvme-loop disk %q created on node %s but no device path returned, output: %s", subsysName, nodeName, raw)
	}
	return device, nil
}

// DeleteVirtualNvmeDisk tears down the NVMe-oF loopback target created by
// CreateVirtualNvmeDisk with the same subsysName.
func DeleteVirtualNvmeDisk(nodeName string, subsysName string) error {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return err
	}
	if _, err := e2e_agent.DeleteNvmeLoopDisk(*nodeIP, subsysName); err != nil {
		return fmt.Errorf("failed to delete nvme-loop disk %q on node %s: %v", subsysName, nodeName, err)
	}
	return nil
}

const vfioConfigMapName = "e2e-vfio-pci-devices"

// GetConfiguredNodeVfioDevice returns the PCI address (BDF) of the NVMe
// drive configured for VFIO passthrough testing on nodeName, read from the
// e2e-vfio-pci-devices configmap (one entry per node).
func GetConfiguredNodeVfioDevice(nodeName string) (string, error) {
	configMap, err := gTestEnv.KubeInt.CoreV1().ConfigMaps(common.NSDefault).Get(context.TODO(), vfioConfigMapName, metaV1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to read %s configmap: %v", vfioConfigMapName, err)
	}
	bdf, ok := configMap.Data[nodeName]
	if !ok {
		return "", fmt.Errorf("no VFIO PCI device configured for node %s", nodeName)
	}
	return bdf, nil
}

// VfioDisk is the result of CreateVirtualVfioDisk. GroundTruth is captured
// before the vfio-pci bind, since the drive is no longer a kernel block
// device afterwards and so cannot be re-read once the pool exists.
type VfioDisk struct {
	PoolURI     string
	GroundTruth *NvmeSmartLogGroundTruth
}

// CreateVirtualVfioDisk binds the NVMe drive configured for nodeName to
// vfio-pci and returns its "pcie://..." pool URI. Pair with
// DeleteVirtualVfioDisk.
func CreateVirtualVfioDisk(nodeName string) (VfioDisk, error) {
	bdf, err := GetConfiguredNodeVfioDevice(nodeName)
	if err != nil {
		return VfioDisk{}, err
	}
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return VfioDisk{}, err
	}
	// capture ground truth first: it must be read while the drive is still
	// kernel-attached, since binding it to vfio-pci removes its kernel
	// block device entirely
	devicePath, err := e2e_agent.ResolveNvmePciDevice(*nodeIP, bdf)
	if err != nil {
		return VfioDisk{}, fmt.Errorf("failed to resolve kernel device for %s on node %s: %v", bdf, nodeName, err)
	}
	devicePath = lastNonEmptyLine(devicePath)

	gt, err := GetNvmeSmartLogGroundTruth(nodeName, devicePath)
	if err != nil {
		return VfioDisk{}, fmt.Errorf("failed to capture ground truth for %s on node %s: %v", devicePath, nodeName, err)
	}

	raw, err := e2e_agent.VfioBind(*nodeIP, bdf)
	if err != nil {
		return VfioDisk{}, fmt.Errorf("failed to bind %s to vfio-pci on node %s: %v, output: %s", bdf, nodeName, err, raw)
	}
	uri := lastNonEmptyLine(raw)
	if uri == "" {
		return VfioDisk{}, fmt.Errorf("%s bound to vfio-pci on node %s but no pcie:// URI returned, output: %s", bdf, nodeName, raw)
	}
	return VfioDisk{PoolURI: uri, GroundTruth: gt}, nil
}

// DeleteVirtualVfioDisk rebinds the node's configured VFIO NVMe drive back
// to its normal driver.
func DeleteVirtualVfioDisk(nodeName string) error {
	bdf, err := GetConfiguredNodeVfioDevice(nodeName)
	if err != nil {
		return err
	}
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return err
	}
	if _, err := e2e_agent.VfioUnbind(*nodeIP, bdf); err != nil {
		return fmt.Errorf("failed to unbind %s from vfio-pci on node %s: %v", bdf, nodeName, err)
	}
	return nil
}

// SmartctlGroundTruth is the subset of `smartctl -a -j <device>` the SMART
// BDDs compare the plugin/metrics output against. Pointer fields are nil
// when smartctl's JSON omits that object, distinguishing "absent" from "0"
// or "false".
type SmartctlGroundTruth struct {
	ModelName       string `json:"model_name"`
	ScsiModelName   string `json:"scsi_model_name"`
	FirmwareVersion string `json:"firmware_version"`
	ScsiRevision    string `json:"scsi_revision"`
	Revision        string `json:"revision"`
	SerialNumber    string `json:"serial_number"`
	SmartStatus     *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current int64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours uint64 `json:"hours"`
	} `json:"power_on_time"`
}

// Model returns the device's model string. Newer smartmontools versions use
// scsi_model_name for SCSI/SAS disks; older ones only report model_name.
func (g *SmartctlGroundTruth) Model() string {
	if g.ScsiModelName != "" {
		return g.ScsiModelName
	}
	return g.ModelName
}

// FirmwareRevision returns the device's firmware/revision string, covering
// the same scsi_revision/revision naming split as Model.
func (g *SmartctlGroundTruth) FirmwareRevision() string {
	if g.ScsiRevision != "" {
		return g.ScsiRevision
	}
	if g.Revision != "" {
		return g.Revision
	}
	return g.FirmwareVersion
}

// GetSmartctlGroundTruth runs `smartctl -a -j` against devicePath on
// nodeName via e2e-agent and decodes the fields the SMART BDDs compare
// against (SATA/SAS disks; NVMe disks use GetNvmeSmartLogGroundTruth).
func GetSmartctlGroundTruth(nodeName string, devicePath string) (*SmartctlGroundTruth, error) {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return nil, err
	}
	raw, err := e2e_agent.Smartctl(*nodeIP, devicePath)
	if err != nil {
		return nil, fmt.Errorf("failed to run smartctl on node %s device %s: %v, output: %s", nodeName, devicePath, err, raw)
	}
	var gt SmartctlGroundTruth
	if err := json.Unmarshal([]byte(raw), &gt); err != nil {
		return nil, fmt.Errorf("failed to unmarshal smartctl output from node %s device %s: %v, output: %s", nodeName, devicePath, err, raw)
	}
	return &gt, nil
}

// NvmeSmartLogGroundTruth is the subset of `nvme smart-log -o json <device>`
// the SMART BDDs compare the plugin/metrics NVMe values against.
type NvmeSmartLogGroundTruth struct {
	CriticalWarning       uint64
	TemperatureKelvin     uint64
	AvailSpare            uint64
	SpareThresh           uint64
	PercentUsed           uint64
	DataUnitsRead         uint64
	DataUnitsWritten      uint64
	HostReads             uint64
	HostWrites            uint64
	ControllerBusyMinutes uint64
	PowerOnHours          uint64
	PowerCycles           uint64
	UnsafeShutdowns       uint64
	MediaErrors           uint64
	NumErrLogEntries      uint64
}

// nvmeLogNumericField reads the first of the given keys present in m as a
// uint64. nvme-cli has renamed some smart-log fields across versions (e.g.
// host_reads/host_read_commands), so callers pass every known alias.
func nvmeLogNumericField(m map[string]interface{}, keys ...string) uint64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := v.(float64); ok {
				return uint64(f)
			}
		}
	}
	return 0
}

// GetNvmeSmartLogGroundTruth runs `nvme smart-log -o json` against
// devicePath on nodeName via e2e-agent and decodes the fields the SMART
// BDDs compare against.
func GetNvmeSmartLogGroundTruth(nodeName string, devicePath string) (*NvmeSmartLogGroundTruth, error) {
	nodeIP, err := GetNodeIPAddress(nodeName)
	if err != nil {
		return nil, err
	}
	raw, err := e2e_agent.NvmeSmartLog(*nodeIP, devicePath)
	if err != nil {
		return nil, fmt.Errorf("failed to run nvme smart-log on node %s device %s: %v, output: %s", nodeName, devicePath, err, raw)
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, fmt.Errorf("failed to unmarshal nvme smart-log output from node %s device %s: %v, output: %s", nodeName, devicePath, err, raw)
	}
	return &NvmeSmartLogGroundTruth{
		CriticalWarning:       nvmeLogNumericField(m, "critical_warning"),
		TemperatureKelvin:     nvmeLogNumericField(m, "temperature"),
		AvailSpare:            nvmeLogNumericField(m, "avail_spare"),
		SpareThresh:           nvmeLogNumericField(m, "spare_thresh"),
		PercentUsed:           nvmeLogNumericField(m, "percent_used"),
		DataUnitsRead:         nvmeLogNumericField(m, "data_units_read"),
		DataUnitsWritten:      nvmeLogNumericField(m, "data_units_written"),
		HostReads:             nvmeLogNumericField(m, "host_reads", "host_read_commands"),
		HostWrites:            nvmeLogNumericField(m, "host_writes", "host_write_commands"),
		ControllerBusyMinutes: nvmeLogNumericField(m, "controller_busy_time"),
		PowerOnHours:          nvmeLogNumericField(m, "power_on_hours"),
		PowerCycles:           nvmeLogNumericField(m, "power_cycles"),
		UnsafeShutdowns:       nvmeLogNumericField(m, "unsafe_shutdowns"),
		MediaErrors:           nvmeLogNumericField(m, "media_errors"),
		NumErrLogEntries:      nvmeLogNumericField(m, "num_err_log_entries"),
	}, nil
}
