package v1

import (
	"encoding/json"
	"fmt"

	"github.com/openebs/openebs-e2e/common"
)

// PoolSmart mirrors the REST PoolSmart model returned by
// `kubectl mayastor get smart pool/pools ... -o json`.
type PoolSmart struct {
	Name     string      `json:"name"`
	PoolUuid string      `json:"poolUuid"`
	Node     string      `json:"node"`
	Disks    []DiskSmart `json:"disks"`
}

// DiskSmart is one entry of PoolSmart.Disks. An unsupported disk has
// Supported=false, an Error and no Smart object.
type DiskSmart struct {
	DiskUri   string `json:"disk_uri"`
	Supported bool   `json:"supported"`
	Smart     *Smart `json:"smart,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Smart carries the cross-transport SMART values plus the transport-specific
// Nvme/Ata payloads. Pointer fields distinguish "device didn't report this
// value" (nil) from a reported zero.
type Smart struct {
	StatusPassed                   *bool         `json:"smart_status_passed,omitempty"`
	TemperatureCelsius             *int64        `json:"temperature_celsius,omitempty"`
	PowerOnHours                   *uint64       `json:"power_on_hours,omitempty"`
	PowerCycles                    *uint64       `json:"power_cycles,omitempty"`
	AvailableSparePercent          *uint64       `json:"available_spare_percent,omitempty"`
	AvailableSpareThresholdPercent *uint64       `json:"available_spare_threshold_percent,omitempty"`
	PercentageUsed                 *uint64       `json:"percentage_used,omitempty"`
	Identity                       SmartIdentity `json:"identity"`
	Nvme                           *NvmeSmart    `json:"nvme,omitempty"`
	Ata                            *AtaSmart     `json:"ata,omitempty"`
}

// SmartIdentity mirrors smart.identity: model/firmware/serial plus the
// transport the disk is attached through ("NVMe", "PCIe", or empty for SAS).
type SmartIdentity struct {
	Model            string `json:"model,omitempty"`
	FirmwareRevision string `json:"firmware_revision,omitempty"`
	SerialNumber     string `json:"serial_number,omitempty"`
	Transport        string `json:"transport,omitempty"`
}

// NvmeSmart mirrors smart.nvme, present only for NVMe (kernel or VFIO/pcie)
// disks.
type NvmeSmart struct {
	CriticalWarning       *uint64             `json:"critical_warning,omitempty"`
	MediaErrors           *uint64             `json:"media_errors,omitempty"`
	UnsafeShutdowns       *uint64             `json:"unsafe_shutdowns,omitempty"`
	DataUnitsRead         *uint64             `json:"data_units_read,omitempty"`
	DataUnitsWritten      *uint64             `json:"data_units_written,omitempty"`
	HostReads             *uint64             `json:"host_reads,omitempty"`
	HostWrites            *uint64             `json:"host_writes,omitempty"`
	ControllerBusyMinutes *uint64             `json:"controller_busy_minutes,omitempty"`
	ErrorLogEntries       []NvmeErrorLogEntry `json:"error_log_entries,omitempty"`
}

// NvmeErrorLogEntry is one entry of nvme.error_log_entries, matching the
// `nvme error-log -o json` ground truth used for comparison in the BDD.
type NvmeErrorLogEntry struct {
	ErrorCount uint64 `json:"error_count"`
	Lba        uint64 `json:"lba,omitempty"`
	Status     string `json:"status,omitempty"`
}

// AtaSmart mirrors smart.ata, present only for SATA disks. Attributes may be
// an empty (never nil) list when the device's attribute table is empty.
type AtaSmart struct {
	Attributes []AtaAttribute `json:"attributes"`
}

// AtaAttribute is one row of the smartctl ATA attribute table.
type AtaAttribute struct {
	Id        int    `json:"attribute_id"`
	Name      string `json:"attribute_name"`
	Value     uint64 `json:"value"`
	Worst     uint64 `json:"worst"`
	Threshold uint64 `json:"threshold"`
	RawValue  uint64 `json:"raw_value"`
}

// GetMayastorCpPoolSmart runs `kubectl mayastor get smart pool <name> -o json`,
// optionally pinning the node with `--node <node>`.
func GetMayastorCpPoolSmart(name string, node ...string) (*PoolSmart, error) {
	args := []string{"-n", common.NSMayastor(), "-ojson", "get", "smart", "pool", name}
	if len(node) > 0 && node[0] != "" {
		args = append(args, "--node", node[0])
	}

	cmd := GetMayastorPluginCmd(args...)
	jsonInput, err := cmd.CombinedOutput()
	err = CheckPluginError(jsonInput, err)
	if err != nil {
		return nil, err
	}

	var response PoolSmart
	if uerr := json.Unmarshal(jsonInput, &response); uerr != nil {
		return nil, fmt.Errorf("%s", string(jsonInput))
	}
	return &response, nil
}

// ListMayastorCpPoolsSmart runs `kubectl mayastor get smart pools <node> -o json`.
func ListMayastorCpPoolsSmart(node string) ([]PoolSmart, error) {
	cmd := GetMayastorPluginCmd("-n", common.NSMayastor(), "-ojson", "get", "smart", "pools", node)
	jsonInput, err := cmd.CombinedOutput()
	err = CheckPluginError(jsonInput, err)
	if err != nil {
		return nil, err
	}

	var response []PoolSmart
	if uerr := json.Unmarshal(jsonInput, &response); uerr != nil {
		return nil, fmt.Errorf("%s", string(jsonInput))
	}
	return response, nil
}
