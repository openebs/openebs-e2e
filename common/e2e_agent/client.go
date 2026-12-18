package e2e_agent

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/openebs/openebs-e2e/common"
	"github.com/openebs/openebs-e2e/common/e2e_config"
	"github.com/openebs/openebs-e2e/common/k8s_portforward"

	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// RestPort is the port on which e2e-agent is listening
const RestPort = 10012

// HugePageCount is the default number of 2MB hugepages created on each node
const HugePageCount = "1024"

// NodeList is the list of nodes to be passed to e2e-agent
type NodeList struct {
	Nodes            []string `json:"nodes"`
	NetworkInterface string   `json:"networkInterface"`
}

type CmdList struct {
	Cmd string `json:"cmd"`
}

// TargetConnection is a single remote service (e.g. one SAN array portal),
// by destination address and port, to be passed to e2e-agent.
type TargetConnection struct {
	TargetIP   string `json:"targetIp"`
	TargetPort int    `json:"targetPort"`
}

type Device struct {
	Device     string `json:"device"`
	Table      string `json:"table"`
	DevicePath string `json:"devicePath"`
	Uuid       string `json:"uuid"`
	FsType     string `json:"fsType"`
}

type ControlledDevice struct {
	Device string `json:"device"`
	State  string `json:"state"`
}

type DiskPool struct {
	Disk string `json:"disk"`
}

type Product struct {
	Product string `json:"product"`
	Pid     string `json:"pid"`
}

type Nvme struct {
	TargetIp string `json:"targetIp"`
	Nqn      string `json:"nqn"`
	HostNqn  string `json:"hostNqn"`
	HostId   string `json:"hostId"`
}

type Disk struct {
	Device         string `json:"device"`
	SeekParam      string `json:"seekParam"`
	BlockSizeParam string `json:"blockSizeParam"`
}

type blkDiscard struct {
	Device  string `json:"device"`
	Options string `json:"options"`
}

type CmpPaths struct {
	Path1 string `json:"path1"`
	Path2 string `json:"path2"`
}

type Lvm struct {
	Pv                          string `json:"pv"`                          // Physical volume
	Vg                          string `json:"vg"`                          // Volume group
	ThinPoolAutoExtendThreshold int    `json:"thinPoolAutoExtendThreshold"` // thin pool auto extend threshold
	ThinPoolAutoExtendPercent   int    `json:"thinPoolAutoExtendPercent"`   // thin pool auto extend percent
}

type LoopDevice struct {
	// Size in bytes
	Size int64 `json:"size"`
	// The backing image name
	// eg: fake123
	ImageName string `json:"imageName"`
	// Image directory
	// eg: /tmp
	ImgDir string `json:"imgDir"`
	// the disk name
	// eg: /tmp/loop9002
	DiskPath string `json:"diskPath"`
	// mount point if any
	MountPoint string `json:"mountPoint"`
}
type Zpool struct {
	PoolDiskPath string `json:"poolDiskPath"`
	PoolName     string `json:"poolName"`
}

type Rdma struct {
	DeviceName    string `json:"deviceName"`
	InterfaceName string `json:"interfaceName"`
}

type NetworkInterface struct {
	NetworkInterface string `json:"networkInterface"`
}

type DevLinkPort struct {
	DevLinkPort string `json:"devLinkPort"`
}

type KernelModule struct {
	Name           string `json:"name"`
	PersistentPath string `json:"persistentPath"`
}

type DmDevice struct {
	Device  string `json:"device"`
	Sectors uint64 `json:"sectors"`
}

// Iscsi carries the parameters for an iscsiadm discovery/login/logout call.
type Iscsi struct {
	Portal    string `json:"portal"`    // "address:port", e.g. "10.0.0.5:3260"
	TargetIqn string `json:"targetIqn"` // required for login/logout
}

// FcHost names one SCSI host to rescan, e.g. "host3" (the basename under
// /sys/class/scsi_host). Channel/Target/Lun make it a targeted scan
// (resolve them first via ListFcRemotePorts); left empty each defaults to
// "-", the SCSI wildcard.
type FcHost struct {
	ScsiHost string `json:"scsiHost"`
	Channel  string `json:"channel"`
	Target   string `json:"target"`
	Lun      string `json:"lun"`
}

// BlockDeviceQuery names a block device by its kernel name, e.g. "sdb" or
// "dm-3" -- not a full /dev path.
type BlockDeviceQuery struct {
	Device string `json:"device"`
}

func sendRequest(reqType, url string, data interface{}) error {
	_, err := sendRequestGetResponse(reqType, url, data, true)
	return err
}

func getAgentAddress(ipAddress string) string {
	addrPort, err := k8s_portforward.PortForwardNode(ipAddress, RestPort)
	if err != nil {
		// port fowarding failed, fall back to using  ipAddress:port
		addrPort = fmt.Sprintf("%s:%d", ipAddress, RestPort)
	}
	return addrPort
}

func sendRequestGetResponse(reqType, url string, data interface{}, verbose bool) (string, error) {
	client := &http.Client{}
	reqData := new(bytes.Buffer)
	if err := json.NewEncoder(reqData).Encode(data); err != nil {
		return "", err
	}
	req, err := http.NewRequest(reqType, url, reqData)
	if err != nil {
		fmt.Print(err.Error())
	}
	req.Header.Add("Accept", "application/json")
	req.Header.Add("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	//nolint:errcheck // Close error is not critical in test cleanup
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("request returned code %d, %v, %s", resp.StatusCode, reqType, url)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if verbose {
		fmt.Printf("resp: %s\n", bodyBytes)
	}
	return string(bodyBytes), nil
}

// UngracefulReboot crashes and reboots the host machine
func UngracefulReboot(serverAddr string) error {
	logf.Log.Info("Executing ungraceReboot", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/ungracefulReboot"
	return sendRequest("POST", url, nil)
}

// IsAgentReachable checks if the agent pod is in reachable
func IsAgentReachable(serverAddr string) error {
	url := "http://" + getAgentAddress(serverAddr) + "/"
	return sendRequest("GET", url, nil)
}

// GracefulReboot reboots the host gracefully
// It is not yet supported
func GracefulReboot(serverAddr string) error {
	logf.Log.Info("Executing gracefulReboot", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/gracefulReboot"
	return sendRequest("POST", url, nil)
}

// DropConnectionsFromNodes creates rules to drop connections from other k8s nodes
func DropConnectionsFromNodes(serverAddr string, nodes []string) error {

	url := "http://" + getAgentAddress(serverAddr) + "/dropConnectionsFromNodes"
	data := NodeList{
		Nodes:            nodes,
		NetworkInterface: e2e_config.GetConfig().NetworkInterface,
	}
	logf.Log.Info("Executing dropConnectionsFromNodes", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// AcceptConnectionsFromNodes removes the rules set by
// DropConnectionsFromNodes so that other k8s nodes can reach this node again
func AcceptConnectionsFromNodes(serverAddr string, nodes []string) error {
	url := "http://" + getAgentAddress(serverAddr) + "/acceptConnectionsFromNodes"
	data := NodeList{
		Nodes:            nodes,
		NetworkInterface: e2e_config.GetConfig().NetworkInterface,
	}
	logf.Log.Info("Executing acceptConnectionsFromNodes", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// DropConnectionToTarget drops this node's outbound traffic to a single
// remote target (e.g. one SAN array portal), leaving every other
// destination reachable -- unlike DropConnectionsFromNodes, which blocks a
// whole source node.
func DropConnectionToTarget(serverAddr, targetIP string, targetPort int) error {
	url := "http://" + getAgentAddress(serverAddr) + "/dropConnectionToTarget"
	data := TargetConnection{
		TargetIP:   targetIP,
		TargetPort: targetPort,
	}
	logf.Log.Info("Executing dropConnectionToTarget", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// AcceptConnectionToTarget removes the rule set by DropConnectionToTarget.
func AcceptConnectionToTarget(serverAddr, targetIP string, targetPort int) error {
	url := "http://" + getAgentAddress(serverAddr) + "/acceptConnectionToTarget"
	data := TargetConnection{
		TargetIP:   targetIP,
		TargetPort: targetPort,
	}
	logf.Log.Info("Executing acceptConnectionToTarget", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// CsiSocketBridgeRequest starts or stops a TCP<->unix-socket proxy on a
// node, by destination socket path and listening port -- see
// StartCsiSocketBridge.
type CsiSocketBridgeRequest struct {
	SocketPath string `json:"socketPath"`
	Port       int    `json:"port"`
}

// StartCsiSocketBridge starts a TCP listener on serverAddr's node, on port,
// that proxies every connection to socketPath -- for reaching a node
// plugin's CSI socket (always on the host filesystem, since kubelet
// requires it there) from outside the cluster the same way this agent's own
// HTTP port is already reached, without needing a kubectl port-forward.
func StartCsiSocketBridge(serverAddr, socketPath string, port int) error {
	url := "http://" + getAgentAddress(serverAddr) + "/startCsiSocketBridge"
	data := CsiSocketBridgeRequest{SocketPath: socketPath, Port: port}
	logf.Log.Info("Executing startCsiSocketBridge", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// StopCsiSocketBridge stops the bridge StartCsiSocketBridge started on
// port, if any -- safe to call even if none was started.
func StopCsiSocketBridge(serverAddr string, port int) error {
	url := "http://" + getAgentAddress(serverAddr) + "/stopCsiSocketBridge"
	data := CsiSocketBridgeRequest{Port: port}
	logf.Log.Info("Executing stopCsiSocketBridge", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// FindMultipathsRequest sets or restores multipath.conf's find_multipaths
// default -- see SetFindMultipaths.
type FindMultipathsRequest struct {
	Value string `json:"value"`
}

// SetFindMultipaths sets multipath.conf's find_multipaths default to value
// ("yes" or "no") on serverAddr's node. The caller must still restart
// multipathd (e.g. via RestartService(serverAddr, "multipathd")) for this
// to take effect, and must call RestoreMultipathConf when done.
func SetFindMultipaths(serverAddr, value string) error {
	url := "http://" + getAgentAddress(serverAddr) + "/setFindMultipaths"
	data := FindMultipathsRequest{Value: value}
	logf.Log.Info("Executing setFindMultipaths", "addr", serverAddr, "data", data)
	return sendRequest("POST", url, data)
}

// RestoreMultipathConf puts back the multipath.conf SetFindMultipaths
// backed up on serverAddr's node, if any -- safe to call even if
// SetFindMultipaths was never called. The caller must still restart
// multipathd for the restored file to take effect.
func RestoreMultipathConf(serverAddr string) error {
	url := "http://" + getAgentAddress(serverAddr) + "/restoreMultipathConf"
	logf.Log.Info("Executing restoreMultipathConf", "addr", serverAddr)
	return sendRequest("POST", url, nil)
}

// DiskPartition performs operation related to disk prtitioning
func DiskPartition(serverAddr string, cmd string) error {
	url := "http://" + getAgentAddress(serverAddr) + "/parted"
	data := CmdList{
		Cmd: cmd,
	}
	var err error
	for retries := 0; retries < 3; retries++ {
		logf.Log.Info("Executing parted", "addr", serverAddr, "data", data)
		err = sendRequest("POST", url, data)
		if err == nil {
			return nil
		}
		time.Sleep(60 * time.Second) // wait before retrying
	}
	return err
}

// CreateFaultyDevice creates a device which returns an error on write IOs
func CreateFaultyDevice(serverAddr, device, table string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/createFaultyDevice"

	data := Device{
		Device: device,
		Table:  table,
	}

	logf.Log.Info("Executing createFaultyDevice", "addr", serverAddr, "data", data)

	// Send request and get wrapped response
	result, err := sendRequestGetResponse("POST", url, data, true)
	if err != nil {
		return result, fmt.Errorf("failed to send request: %v", err)
	}

	// Unwrap response
	out, errCode, err := UnwrapResult(result)
	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	// Check agent error code
	if errCode != ErrNone {
		return out, fmt.Errorf(
			"createFaultyDevice failed: errCode=%d output=%s",
			errCode, out,
		)
	}

	logf.Log.Info("createFaultyDevice succeeded", "output", out)

	return out, nil
}

// ReloadDevice reloads an existing DM device with a new table (used for runtime fault injection)
func ReloadDevice(serverAddr, device, table string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/reloadDevice"

	data := Device{
		Device: device,
		Table:  table,
	}

	logf.Log.Info("Executing reloadDevice", "addr", serverAddr, "data", data)

	// Send request and get wrapped response
	result, err := sendRequestGetResponse("POST", url, data, true)
	if err != nil {
		return result, fmt.Errorf("failed to send request: %v", err)
	}

	// Unwrap response
	out, errCode, err := UnwrapResult(result)
	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	// Check agent error code
	if errCode != ErrNone {
		return out, fmt.Errorf(
			"reloadDevice failed: errCode=%d output=%s",
			errCode, out,
		)
	}

	logf.Log.Info("reloadDevice succeeded", "output", out)

	return out, nil
}

// DeleteFaultyDevice deletes a device which returns an error on write IOs
func DeleteFaultyDevice(serverAddr, device string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/deleteFaultyDevice"

	data := Device{
		Device: device,
	}

	logf.Log.Info("Executing deleteFaultyDevice", "addr", serverAddr, "data", data)

	result, err := sendRequestGetResponse("POST", url, data, true)
	if err != nil {
		return result, fmt.Errorf("failed to send request: %v", err)
	}

	out, errCode, err := UnwrapResult(result)
	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	if errCode != ErrNone {
		return out, fmt.Errorf("deleteFaultyDevice failed: errCode=%d output=%s", errCode, out)
	}

	logf.Log.Info("deleteFaultyDevice succeeded", "output", out)

	return out, nil
}

// ControlDevice sets the specified to the specified state
// by writing to /sys/block/<device e.g. sdb>/device/state
// The only accepted states are "running" and "offline"
func ControlDevice(serverAddr string, device string, state string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/devicecontrol"
	data := ControlledDevice{
		Device: device,
		State:  state,
	}
	logf.Log.Info("Executing devicecontrol", "addr", serverAddr, "data", data)
	return sendRequestGetResponse("POST", url, data, false)
}

// KillIoEngine use kill -9 against the mayastor
func KillIoEngine(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/killioengine"
	logf.Log.Info("Executing killioengine", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, true)
}

// KillCsiController use kill -9 against the mayastor csi controller process
func KillCsiController(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/killCsiController"
	logf.Log.Info("Executing killCsiController", "addr", serverAddr)
	result, err := sendRequestGetResponse("POST", url, nil, true)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, errCode, err := UnwrapResult(result)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// KillCsiNode use kill -9 against the mayastor csi node process
func KillCsiNode(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/killCsiNode"
	logf.Log.Info("Executing killCsiNode", "addr", serverAddr)
	result, err := sendRequestGetResponse("POST", url, nil, true)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, errCode, err := UnwrapResult(result)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// Flushcache flush the container engine cache
func FlushDiskWriteCache(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/flushDiskWriteCache"
	logf.Log.Info("Executing flushcache", "addr", serverAddr)
	encodedresult, err := sendRequestGetResponse("POST", url, nil, true)
	if err != nil {
		return encodedresult, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		return encodedresult, fmt.Errorf("failed to unwrap result, error: %s", err.Error())
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to flush container engine cache, errcode %d", e2eagenterrcode)
	}
	return out, err
}

// GetDeviceState sends the disk pool device status
func GetDeviceState(serverAddr string, disk string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/getdevicestate"
	data := DiskPool{
		Disk: disk,
	}
	logf.Log.Info("Executing getdevicestate", "addr", serverAddr, "data", data)
	return sendRequestGetResponse("POST", url, data, false)
}

// GetHostID returns the nvme host ID of the node where e2e-agent is running
func GetHostID(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/gethostid"
	logf.Log.Info("Executing gethostid", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, false)
}

// NvmeConnect to connect to the target
func NvmeConnect(serverAddr string, targetIp string, nqn string, hostNqn string) (string, error) {
	data := Nvme{
		TargetIp: targetIp,
		Nqn:      nqn,
		HostNqn:  hostNqn,
		HostId:   "",
	}
	hostId, err := GetHostID(serverAddr)
	if err != nil {
		return "", fmt.Errorf("failed to get host ID, error: %s", err.Error())
	}
	data.HostId = hostId
	logf.Log.Info("Executing nvmeconnect", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmeconnect"
	return sendRequestGetResponse("POST", url, data, false)
}

// NvmeDisconnect to disconnect to the nvme target
func NvmeDisconnect(serverAddr string, nqn string) (string, error) {
	data := Nvme{
		Nqn: nqn,
	}
	logf.Log.Info("Executing nvmedisconnect", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmedisconnect"
	return sendRequestGetResponse("POST", url, data, false)
}

// NvmeList list nvme target
func NvmeList(serverAddr string) (string, error) {
	logf.Log.Info("Executing nvmelist", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmelist"
	return sendRequestGetResponse("POST", url, nil, false)
}

// NvmeListSubSys list nvme target
func NvmeListSubSys(serverAddr string) (string, error) {
	logf.Log.Info("Executing nvmlistsubsys", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmelistsubsys"
	return sendRequestGetResponse("POST", url, nil, false)
}

// NvmeControllerAttrs reads each local NVMe/TCP controller's live
// ctrl_loss_tmo, reconnect_delay, kato (keep_alive_tmo), queue_count,
// state, address, subsysnqn, hostnqn and cntlid from sysfs, as
// "nvmeX.attr=value" lines.
func NvmeControllerAttrs(serverAddr string) (string, error) {
	logf.Log.Info("Executing nvmecontrollerattrs", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmecontrollerattrs"
	return sendRequestGetResponse("POST", url, nil, false)
}

// checksum the device
// the returned format is <checksum> <size> <device>
func ChecksumDevice(serverAddr string, devicePath string) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing checksumdevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/checksumdevice"
	return sendRequestGetResponse("POST", url, data, false)
}

// fsCheck the device
func FsCheckDevice(serverAddr string, devicePath string, fsType common.FileSystemType) (string, error) {
	data := Device{
		DevicePath: devicePath,
		FsType:     string(fsType),
	}
	logf.Log.Info("Executing fscheckdevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/fscheckdevice"
	result, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, errCode, err := UnwrapResult(result)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// Performs fscheck equivalent for XFS filesystem
func XFSCheckDevice(serverAddr string, devicePath string, fsType common.FileSystemType) (string, error) {
	data := Device{
		DevicePath: devicePath,
		FsType:     string(fsType),
	}
	logf.Log.Info("Executing fscheckdevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/xfscheckdevice"
	result, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, errCode, err := UnwrapResult(result)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// fsFreeze the device
func FsFreezeDevice(serverAddr string, devicePath string, fsType common.FileSystemType) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing fsfreezedevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/fsfreezedevice"
	result, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, errCode, err := UnwrapResult(result)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// fsUnfreeze the device
func FsUnfreezeDevice(serverAddr string, devicePath string) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing fsUnfreezedevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/fsunfreezedevice"
	result, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, errCode, err := UnwrapResult(result)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// ListDevice list device
func ListDevice(serverAddr string) (string, error) {
	logf.Log.Info("Executing listdevice", "addr", serverAddr)
	logf.Log.Info("Executing getaddress", "addr", getAgentAddress(serverAddr))
	url := "http://" + getAgentAddress(serverAddr) + "/listdevice"
	return sendRequestGetResponse("POST", url, nil, false)
}

// ZeroingDisk replace every block of ‘sda’ with zeroes.
func ZeroingDisk(serverAddr string, device string, seekParam string, blockSizeParam string) (string, error) {
	data := Disk{
		Device:         device,
		SeekParam:      seekParam,
		BlockSizeParam: blockSizeParam,
	}
	logf.Log.Info("Executing zeroingdisk", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/zeroingdisk"
	return sendRequestGetResponse("POST", url, data, false)
}

// ListReservation list revervation report
func ListReservation(serverAddr string, devicePath string) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing listreservation", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/listreservation"
	return sendRequestGetResponse("POST", url, data, false)
}

// Smartctl returns the raw `smartctl -a -j <devicePath>` JSON output, the
// ground truth the SMART feature's plugin/metrics output is compared against.
func Smartctl(serverAddr string, devicePath string) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing smartctl", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/smartctl"
	return sendRequestGetResponse("POST", url, data, false)
}

// NvmeSmartLog returns the raw `nvme smart-log <devicePath> -o json` output.
func NvmeSmartLog(serverAddr string, devicePath string) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing nvmesmartlog", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmesmartlog"
	return sendRequestGetResponse("POST", url, data, false)
}

// NvmeErrorLog returns the raw `nvme error-log <devicePath> -o json` output.
func NvmeErrorLog(serverAddr string, devicePath string) (string, error) {
	data := Device{
		DevicePath: devicePath,
	}
	logf.Log.Info("Executing nvmeerrorlog", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmeerrorlog"
	return sendRequestGetResponse("POST", url, data, false)
}

// Lsblk returns the raw `lsblk --json` output of the node, the basis for
// classifying its disks by transport (nvme/sata/sas) when a BDD step needs
// "a real kernel-attached <transport> disk".
func Lsblk(serverAddr string) (string, error) {
	logf.Log.Info("Executing lsblk", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/lsblk"
	return sendRequestGetResponse("POST", url, nil, false)
}

// ScsiDebugDiskRequest is the request body for CreateScsiDebugDisk.
type ScsiDebugDiskRequest struct {
	SizeMB int `json:"sizeMB"`
}

// CreateScsiDebugDisk loads scsi_debug on the node to create a virtual
// SCSI/SAS disk and returns its "/dev/sdX" path. Only one scsi_debug-backed
// disk is supported per node at a time.
func CreateScsiDebugDisk(serverAddr string, sizeMB int) (string, error) {
	data := ScsiDebugDiskRequest{SizeMB: sizeMB}
	logf.Log.Info("Creating scsi_debug disk", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/scsidebugcreate"
	return sendRequestGetResponse("POST", url, data, false)
}

// DeleteScsiDebugDisk unloads scsi_debug on the node, removing the virtual
// disk created by CreateScsiDebugDisk.
func DeleteScsiDebugDisk(serverAddr string) (string, error) {
	logf.Log.Info("Deleting scsi_debug disk", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/scsidebugdelete"
	return sendRequestGetResponse("POST", url, nil, false)
}

// NvmeLoopDiskRequest is the request body for CreateNvmeLoopDisk and
// DeleteNvmeLoopDisk. SubsysName must be unique per concurrently-active
// virtual disk on the node; Model/Serial are optional, create-only.
type NvmeLoopDiskRequest struct {
	SubsysName string `json:"subsysName"`
	SizeMB     int    `json:"sizeMB"`
	Model      string `json:"model,omitempty"`
	Serial     string `json:"serial,omitempty"`
}

// CreateNvmeLoopDisk sets up an NVMe-oF loopback target (nvmet+nvme-loop) on
// the node, backed by a sparse file, and returns the resulting real
// "/dev/nvmeXnY" path. req.SubsysName must be unique per concurrently-active
// virtual disk on the node.
func CreateNvmeLoopDisk(serverAddr string, req NvmeLoopDiskRequest) (string, error) {
	logf.Log.Info("Creating nvme-loop disk", "addr", serverAddr, "data", req)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmeloopcreate"
	return sendRequestGetResponse("POST", url, req, false)
}

// DeleteNvmeLoopDisk tears down the NVMe-oF loopback target created by
// CreateNvmeLoopDisk with the same subsysName.
func DeleteNvmeLoopDisk(serverAddr string, subsysName string) (string, error) {
	data := NvmeLoopDiskRequest{SubsysName: subsysName}
	logf.Log.Info("Deleting nvme-loop disk", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmeloopdelete"
	return sendRequestGetResponse("POST", url, data, false)
}

// NvmeConnectWithHostId to connect to the target
func NvmeConnectWithHostId(serverAddr string, targetIp string, nqn string, hostNqn string, hostId string) (string, error) {
	data := Nvme{
		TargetIp: targetIp,
		Nqn:      nqn,
		HostNqn:  hostNqn,
		HostId:   hostId,
	}
	logf.Log.Info("Executing nvmeconnectwithhostid", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/nvmeconnectwithhostid"
	return sendRequestGetResponse("POST", url, data, false)
}

func BlkDiscard(serverAddr string, device string, options string) (string, error) {
	data := blkDiscard{
		Device:  device,
		Options: options,
	}
	logf.Log.Info("Executing blkdiscard on node", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/blkdiscard"
	res, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		return res, err
	}
	return "", err
}

type Stats struct {
	ServiceAddr string `json:"serviceAddr"`
}

func GetStats(agentAddr string, serviceAddr string) (string, error) {
	logf.Log.Info("Executing GetStats", "e2eagent node", agentAddr, "service", serviceAddr)
	data := Stats{
		ServiceAddr: serviceAddr,
	}

	url := "http://" + getAgentAddress(agentAddr) + "/stats"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to get stats, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("GetStats succeeded", "output", out)
	return out, err
}

// ZeroHugePages sets Huge Pages value to 0 on the selected node
func ZeroHugePages(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/hugepagezero"
	logf.Log.Info("Executing hugepagezero", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, false)
}

type E2eAgentErrcode int

const (
	// general errors
	ErrNone       E2eAgentErrcode = 0
	ErrGeneral    E2eAgentErrcode = 1
	ErrJsonDecode E2eAgentErrcode = 2
	ErrJsonEncode E2eAgentErrcode = 3
	ErrReadFail   E2eAgentErrcode = 4
	ErrExecFailed E2eAgentErrcode = 5

	// stats errors
	ErrConnectFail E2eAgentErrcode = 101
)

type E2eAgentError struct {
	Output    string          `json:"output"`
	Errorcode E2eAgentErrcode `json:"errorcode"`
}

func UnwrapResult(res string) (string, E2eAgentErrcode, error) {
	var response E2eAgentError
	var err error
	if err = json.Unmarshal([]byte(res), &response); err != nil {
		logf.Log.Info("Failed to Unmarshal response", "Response string", res)
		return "", -1, err
	}
	return response.Output, response.Errorcode, err
}

// cmp 2 devices
func Cmp(serverAddr string, path1 string, path2 string) (string, error) {
	data := CmpPaths{
		Path1: path1,
		Path2: path2,
	}
	logf.Log.Info("Executing cmp", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/cmp"
	result, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		return result, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	b64out, errCode, err := UnwrapResult(result)
	out, _ := base64.StdEncoding.DecodeString(b64out)
	if err == nil && errCode == 0 {
		return string(out), nil
	}
	return string(out), fmt.Errorf("errCode=%v ; err=%v", errCode, err)
}

// LvmListVg list lvm vg
func LvmListVg(serverAddr string) (string, error) {
	logf.Log.Info("Executing LvmListVg", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmlistvg"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to get lvm vg, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmListVg succeeded", "output", out)
	return out, err
}

// LvmListPv list lvm pv
func LvmListPv(serverAddr string) (string, error) {
	logf.Log.Info("Executing LvmListPv", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmlistpv"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to get lvm pv, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmListPv succeeded", "output", out)
	return out, err
}

// LvmVersion get lvm version
func LvmVersion(serverAddr string) (string, error) {
	logf.Log.Info("Executing LvmVersion", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmversion"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to get lvm version, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmVersion succeeded", "output", out)
	return out, err
}

// LvmCreatePv create lvm pv
func LvmCreatePv(serverAddr string, pvDiskPath string) (string, error) {
	data := Lvm{
		Pv: pvDiskPath,
	}
	logf.Log.Info("Executing lvmcreatepv", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmcreatepv"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to create lvm pv, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmCreatePv succeeded", "output", out)
	return out, err
}

// LvmCreateVg create lvm vg
func LvmCreateVg(serverAddr string, pvDiskPath string, vgName string) (string, error) {
	data := Lvm{
		Pv: pvDiskPath,
		Vg: vgName,
	}
	logf.Log.Info("Executing lvmcreatevg", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmcreatevg"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to create lvm pv, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmCreateVg succeeded", "output", out)
	return out, err
}

// LvmRemovePv remove lvm pv
func LvmRemovePv(serverAddr string, pvDiskPath string) (string, error) {
	data := Lvm{
		Pv: pvDiskPath,
	}
	logf.Log.Info("Executing lvmremovepv", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmremovepv"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to remove lvm pv, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmRemovePv succeeded", "output", out)
	return out, err
}

// LvmRemoveVg remove lvm vg
func LvmRemoveVg(serverAddr string, vgName string) (string, error) {
	data := Lvm{
		Vg: vgName,
	}
	logf.Log.Info("Executing lvmremovevg", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmremovevg"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to remove lvm vg, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmRemoveVg succeeded", "output", out)
	return out, err
}

// LvmThinPoolAutoExtendThreshold update lvm thin pool auto extend threshold value
func LvmThinPoolAutoExtendThreshold(serverAddr string, thinPoolAutoExtendThreshold int) (string, error) {
	data := Lvm{
		ThinPoolAutoExtendThreshold: thinPoolAutoExtendThreshold,
	}
	logf.Log.Info("Executing lvmthinpoolautoextendthreshold", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmthinpoolautoextendthreshold"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to update lvm thin pool auto extend threshold, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmThinPoolAutoExtendThreshold succeeded", "output", out)
	return out, err
}

// LvmThinPoolAutoExtendPercent update lvm thin pool auto extend percent value
func LvmThinPoolAutoExtendPercent(serverAddr string, thinPoolAutoExtendPercent int) (string, error) {
	data := Lvm{
		ThinPoolAutoExtendPercent: thinPoolAutoExtendPercent,
	}
	logf.Log.Info("Executing lvmthinpoolautoextendpercent", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmthinpoolautoextendpercent"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to update lvm thin pool auto extend percent, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmThinPoolAutoExtendPercent succeeded", "output", out)
	return out, err
}

// CreateLoopDevice create loop device
func CreateLoopDevice(serverAddr string, size int64, imageDir string) (LoopDevice, error) {
	data := LoopDevice{
		ImgDir: imageDir,
		Size:   size,
	}
	logf.Log.Info("Executing createloopdevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/createloopdevice"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return data, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return data, err
	}
	if e2eagenterrcode != ErrNone {
		return data, fmt.Errorf("failed to create loop device, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("CreateLoopDevice succeeded", "output", out)

	if err = json.Unmarshal([]byte(out), &data); err != nil {
		logf.Log.Info("Failed to unmarshal loop device", "output", out)
		return data, err
	}
	logf.Log.Info("loop device", "data", data)
	return data, err
}

// DeleteLoopDevice delete loop device
func DeleteLoopDevice(serverAddr string, diskPath string, imageName string) (string, error) {
	data := LoopDevice{
		DiskPath:  diskPath,
		ImageName: imageName,
	}
	logf.Log.Info("Executing deleteloopdevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/deleteloopdevice"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to delete loop device, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("DeleteLoopDevice succeeded", "output", out)
	return out, err
}

// ZfsListPool list zfs pool
func ZfsListPool(serverAddr string) (string, error) {
	logf.Log.Info("Executing ZfsListPool", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/zfslistpool"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to list zfs pool, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ZfsListPool succeeded", "output", out)
	return out, err
}

// ZfsVersion get zfs version
func ZfsVersion(serverAddr string) (string, error) {
	logf.Log.Info("Executing ZfsVersion", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/zfsversion"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to get zfs version, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ZfsVersion succeeded", "output", out)
	return out, err
}

// ZfsCreatePool create zfs pool
func ZfsCreatePool(serverAddr string, poolDiskPath string, poolName string) (string, error) {
	data := Zpool{
		PoolDiskPath: poolDiskPath,
		PoolName:     poolName,
	}
	logf.Log.Info("Executing ZfsCreatePool", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/zfscreatepool"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to create zfs pool, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ZfsCreatePool succeeded", "output", out)
	return out, err
}

// ZfsDestroyPool destroy zfs pool
func ZfsDestroyPool(serverAddr string, poolName string) (string, error) {
	data := Zpool{
		PoolName: poolName,
	}
	logf.Log.Info("Executing ZfsDestroyPool", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/zfsdestroypool"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to destroy zfs pool, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ZfsDestroyPool succeeded", "output", out)
	return out, err
}

// CreateHostPathDisk creates hostpath disk
func CreateHostPathDisk(serverAddr string, diskPath string, mountPoint string) error {
	data := LoopDevice{
		DiskPath:   diskPath,
		MountPoint: mountPoint,
	}
	logf.Log.Info("Executing createhostpathdisk", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/createhostpathdisk"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return err
	}
	if e2eagenterrcode != ErrNone {
		return fmt.Errorf("failed to create hostapth disk, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("CreateHostPathDisk succeeded", "output", out)
	return err
}

// RemoveHostPathDisk removes hostapth disk
func RemoveHostPathDisk(serverAddr string, diskPath string, mountPoint string) error {
	data := LoopDevice{
		DiskPath:   diskPath,
		MountPoint: mountPoint,
	}
	logf.Log.Info("Executing removehostpathdisk", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/removehostpathdisk"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return err
	}
	if e2eagenterrcode != ErrNone {
		return fmt.Errorf("failed to remove hostapth disk, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("RemoveHostPathDisk succeeded", "output", out)
	return err
}

// LvmLvChangeMonitor monitor lvm lv
func LvmLvChangeMonitor(serverAddr string, vgName string) (string, error) {
	data := Lvm{
		Vg: vgName,
	}
	logf.Log.Info("Executing lvchange", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmlvchangemonitor"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to monitor lvm lv, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmLvChangeMonitor succeeded", "output", out)
	return out, err
}

// LvmLvRemoveThinPool delete lvm thin pool lv
func LvmLvRemoveThinPool(serverAddr string, vgName string) (string, error) {
	data := Lvm{
		Vg: vgName,
	}
	logf.Log.Info("Executing lvchange", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/lvmlvremovethinpool"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to remove lvm thin pool lv, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("LvmLvRemoveThinPool succeeded", "output", out)
	return out, err
}

// ListRdmaDevice get pre-created and available RDMA device
func ListRdmaDevice(serverAddr string) (string, error) {
	logf.Log.Info("Executing GetRdmaDevice", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/listrdmadevice"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to list available RDMA device, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ListRdmaDevice succeeded", "output", out)
	return out, err
}

// CreateRdmaDevice create rdma device
func CreateRdmaDevice(serverAddr string, deviceName string, interfaceName string) (string, error) {
	data := Rdma{
		DeviceName:    deviceName,
		InterfaceName: interfaceName,
	}
	logf.Log.Info("Executing CreateRdmaDevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/createrdmadevice"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to create rdma device, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("CreateRdmaDevice succeeded", "output", out)
	return out, err
}

// DeleteRdmaDevice destroy rdma device
func DeleteRdmaDevice(serverAddr string, deeviceName string) (string, error) {
	data := Rdma{
		DeviceName: deeviceName,
	}
	logf.Log.Info("Executing DeleteRdmaDevice", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/deleterdmadevice"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to delete rdma device, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("DeleteRdmaDevice succeeded", "output", out)
	return out, err
}

// EnableNetworkInterface enable network interface
func EnableNetworkInterface(serverAddr string, interfaceName string) (string, error) {
	data := NetworkInterface{
		NetworkInterface: interfaceName,
	}
	logf.Log.Info("Executing EnableNetworkInterface", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/enablenetworkinterface"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to enable network interface, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("EnableNetworkInterface succeeded", "output", out)
	return out, err
}

// DisableNetworkInterface disable network interface
func DisableNetworkInterface(serverAddr string, interfaceName string) (string, error) {
	data := NetworkInterface{
		NetworkInterface: interfaceName,
	}
	logf.Log.Info("Executing DisableNetworkInterface", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/disablenetworkinterface"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to disable network interface, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("DeleteRdmaDevice succeeded", "output", out)
	return out, err
}

// ListDevLink list dev link
func ListDevLink(serverAddr string) (string, error) {
	logf.Log.Info("Executing ListDevLink", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/listdevlink"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}

	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to list available dev link , errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ListDevLink succeeded", "output", out)
	return out, err
}

// EnableDevLink enable dev link
func EnableDevLink(serverAddr string, devLinkPortName string) (string, error) {
	data := DevLinkPort{
		DevLinkPort: devLinkPortName,
	}
	logf.Log.Info("Executing EnableDevLink", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/enabledevlink"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to create rdma device, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("EnableDevLink succeeded", "output", out)
	return out, err
}

// DisableDevLink disable dev link
func DisableDevLink(serverAddr string, devLinkPortName string) (string, error) {
	data := DevLinkPort{
		DevLinkPort: devLinkPortName,
	}
	logf.Log.Info("Executing DisableDevLink", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/disabledevlink"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to disable dev link, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("DisableDevLink succeeded", "output", out)
	return out, err
}

// DropIncomingTrafficOnNode drops incoming traffic on the node
// This is used to simulate a network failure for testing purposes.
func DropIncomingTrafficOnNode(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/dropIncomingTrafficOnNode"
	logf.Log.Info("Executing dropIncomingTrafficOnNode", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, true)
}

// AcceptIncomingTrafficOnNode accepts incoming traffic on the node
// This is used to restore network connectivity after a simulated failure.
func AcceptIncomingTrafficOnNode(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/acceptIncomingTrafficOnNode"
	logf.Log.Info("Executing acceptIncomingTrafficOnNode", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, true)
}

// LoadKernelModule loads a kernel module
func LoadKernelModule(serverAddr string, moduleName string) (string, error) {
	data := KernelModule{
		Name: moduleName,
	}
	logf.Log.Info("Executing LoadKernelModule", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/loadKernelModule"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to load kernel module, errcode %d", e2eagenterrcode)
	}
	return out, nil
}

// UnloadKernelModule unloads a kernel module
func UnloadKernelModule(serverAddr string, moduleName string) (string, error) {
	data := KernelModule{
		Name: moduleName,
	}
	logf.Log.Info("Executing UnloadKernelModule", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/unloadKernelModule"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to unload kernel module, errcode %d", e2eagenterrcode)
	}
	return out, err
}

// IsKernelModuleLoaded checks if a kernel module is installed and loaded
func IsKernelModuleLoaded(serverAddr string, moduleName string) (bool, error) {
	data := KernelModule{
		Name: moduleName,
	}
	logf.Log.Info("Executing IsKernelModuleLoaded", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/isKernelModuleLoaded"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		// return a bool (false) on error
		return false, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return false, err
	}
	if e2eagenterrcode != ErrNone {
		return false, fmt.Errorf("failed to check if module is loaded, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("IsKernelModuleLoaded succeeded", "output", out)
	return out == "1", err
}

// IsPackageInstalled checks if an os package is installed
func IsPackageInstalled(serverAddr string, packageName string) (bool, error) {
	logf.Log.Info("Executing IsPackageInstalled", "addr", serverAddr, "packageName", packageName)
	url := "http://" + getAgentAddress(serverAddr) + "/isPackageInstalled"
	encodedresult, err := sendRequestGetResponse("POST", url, packageName, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return false, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return false, err
	}
	if e2eagenterrcode != ErrNone {
		return false, fmt.Errorf("failed to check if package is installed, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("IsPackageInstalled succeeded", "output", out)
	return out == "0", err
}

// IsKernelModulePersistent checks if a kernel module is set to load persistently on boot
func IsKernelModulePersistent(serverAddr string, moduleName string, filename string) (bool, error) {
	data := KernelModule{
		Name:           moduleName,
		PersistentPath: "/etc/modules-load.d/" + filename + ".conf",
	}
	logf.Log.Info("Executing IsKernelModulePersistent", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/isKernelModulePersistent"
	encodedresult, err := sendRequestGetResponse("POST", url, data, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		// return a bool (false) on error
		return false, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return false, err
	}
	if e2eagenterrcode != ErrNone {
		return false, fmt.Errorf("failed to check if module is persistent, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("IsKernelModulePersistent succeeded", "output", out)
	return out == "1", err
}

func RestartService(serverAddr string, serviceName string) (string, error) {
	logf.Log.Info("Executing RestartService", "addr", serverAddr, "data", serviceName)
	url := "http://" + getAgentAddress(serverAddr) + "/restartService"
	encodedresult, err := sendRequestGetResponse("POST", url, serviceName, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to restart service, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("RestartService succeeded", "output", out)
	return out, nil
}

// StartRpcGssdService starts the gssd service on the node
func StartRpcGssdService(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/startRpcGssdService"
	logf.Log.Info("Executing startRpcGssdService", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, true)
}

// StopRpcGssdService stops the gssd service on the node
func StopRpcGssdService(serverAddr string) (string, error) {
	url := "http://" + getAgentAddress(serverAddr) + "/stopRpcGssdService"
	logf.Log.Info("Executing stopRpcGssdService", "addr", serverAddr)
	return sendRequestGetResponse("POST", url, nil, true)
}

func GetProcessID(serverAddr string, processName string) (string, error) {

	logf.Log.Info("Executing GetProcessID", "addr", serverAddr, "data", processName)
	url := "http://" + getAgentAddress(serverAddr) + "/getProcessID"
	encodedresult, err := sendRequestGetResponse("POST", url, processName, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to get process ID, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("GetProcessID succeeded", "output", out)
	return out, nil
}

func ConfigureNonPersistentHugePages(serverAddr string) (string, error) {
	logf.Log.Info("Executing ConfigureNonPersistentHugePages", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/configureNonPersistentHugePages"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return encodedresult, err
	}
	if e2eagenterrcode != ErrNone {
		return out, fmt.Errorf("failed to configure non-persistent huge pages, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("ConfigureNonPersistentHugePages succeeded", "output", out)
	return out, err
}

func IsHugePagesConfigured(serverAddr string) (bool, error) {
	logf.Log.Info("Executing IsHugePagesConfigured", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/isHugePagesConfigured"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		// return a bool (false) on error
		return false, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return false, err
	}
	if e2eagenterrcode != ErrNone {
		return false, fmt.Errorf("failed to check if huge pages are configured, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("IsHugePagesConfigured succeeded", "output", out)
	return out == HugePageCount, err
}

// IsHugePagesPersistent checks if huge pages are persistent on the node
func IsHugePagesPersistent(serverAddr string) (bool, error) {
	logf.Log.Info("Executing IsHugePagesPersistent", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/isHugePagesPersistent"
	encodedresult, err := sendRequestGetResponse("POST", url, nil, false)
	if err != nil {
		logf.Log.Info("sendRequestGetResponse", "encodedresult", encodedresult, "error", err.Error())
		// return a bool (false) on error
		return false, fmt.Errorf("failed to send command to e2e-agent, error: %s", err.Error())
	}
	out, e2eagenterrcode, err := UnwrapResult(encodedresult)
	if err != nil {
		logf.Log.Info("unwrap failed", "encodedresult", encodedresult, "error", err.Error())
		return false, err
	}
	if e2eagenterrcode != ErrNone {
		return false, fmt.Errorf("failed to check if huge pages are persistent, errcode %d", e2eagenterrcode)
	}
	logf.Log.Info("IsHugePagesPersistent succeeded", "output", out)
	return out == HugePageCount, err
}

type dmResponse struct {
	Output    string `json:"output"`
	ErrorCode int    `json:"errorcode"`
}

func GetDeviceSizeInSectors(nodeAddr, device string) (uint64, error) {
	url := "http://" + getAgentAddress(nodeAddr) + "/dm/getDeviceSectors"

	addr := getAgentAddress(nodeAddr)

	logf.Log.Info("GetDeviceSizeInSectors: resolved agent address",
		"node", nodeAddr,
		"addr", addr,
	)

	resp, err := sendRequestGetResponse(
		"POST",
		url,
		DmDevice{Device: device},
		false,
	)
	if err != nil {
		return 0, err
	}

	var out dmResponse
	if err := json.Unmarshal([]byte(resp), &out); err != nil {
		return 0, fmt.Errorf("failed to parse JSON response %q: %w", resp, err)
	}

	if out.ErrorCode != 0 {
		return 0, fmt.Errorf("device sector command failed with errorcode %d", out.ErrorCode)
	}

	sectors, err := strconv.ParseUint(out.Output, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("failed to parse sectors %q: %w", out.Output, err)
	}

	return sectors, nil
}

func SetupTimeoutDevice(node, disk string) (string, error) {
	logf.Log.Info("Start SetupTimeoutDevice", "node", node, "disk", disk)

	sectors, err := GetDeviceSizeInSectors(node, disk)
	if err != nil {
		return "", err
	}
	logf.Log.Info("Got device sectors", "sectors", sectors)

	url := "http://" + getAgentAddress(node) + "/dm/createPassThrough"

	data := DmDevice{
		Device:  disk,
		Sectors: sectors,
	}

	logf.Log.Info("Sending request to agent", "url", url, "data", data)

	result, err := sendRequestGetResponse("POST", url, data, true)

	logf.Log.Info("Received response from agent", "result", result, "err", err)

	if err != nil {
		return result, fmt.Errorf("request failed: %v", err)
	}

	out, code, err := UnwrapResult(result)

	logf.Log.Info("Unwrapped result", "out", out, "code", code, "err", err)

	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	if code != ErrNone {
		return out, fmt.Errorf("setup timeout failed: errCode=%d output=%s", code, out)
	}

	type dmCreateResp struct {
		Device string `json:"device"`
	}

	var resp dmCreateResp
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return "", fmt.Errorf("failed to parse response %q: %v", out, err)
	}

	timeoutDevice := "/dev/mapper/" + resp.Device

	logf.Log.Info("Setup complete", "timeoutDevice", timeoutDevice)

	return timeoutDevice, nil
}

func InjectIOTimeout(nodeAddr, disk string) (string, error) {
	url := "http://" + getAgentAddress(nodeAddr) + "/dm/suspend"

	data := DmDevice{Device: disk}

	logf.Log.Info("Executing InjectIOTimeout", "addr", nodeAddr, "data", data)

	result, err := sendRequestGetResponse("POST", url, data, true)
	if err != nil {
		return result, fmt.Errorf("request failed: %v", err)
	}

	out, code, err := UnwrapResult(result)
	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	if code != ErrNone {
		return out, fmt.Errorf("inject timeout failed: errCode=%d output=%s", code, out)
	}

	logf.Log.Info("InjectIOTimeout succeeded", "output", out)

	return out, nil
}

func RecoverIOTimeout(nodeAddr, disk string) (string, error) {
	url := "http://" + getAgentAddress(nodeAddr) + "/dm/resume"

	data := DmDevice{Device: disk}

	logf.Log.Info("Executing RecoverIOTimeout", "addr", nodeAddr, "data", data)

	result, err := sendRequestGetResponse("POST", url, data, true)
	if err != nil {
		return result, fmt.Errorf("request failed: %v", err)
	}

	out, code, err := UnwrapResult(result)
	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	if code != ErrNone {
		return out, fmt.Errorf("recover timeout failed: errCode=%d output=%s", code, out)
	}

	logf.Log.Info("RecoverIOTimeout succeeded", "output", out)

	return out, nil
}

func CleanupTimeoutDevice(nodeAddr, disk string) (string, error) {
	url := "http://" + getAgentAddress(nodeAddr) + "/dm/remove"

	data := DmDevice{Device: disk}

	logf.Log.Info("Executing CleanupTimeoutDevice", "addr", nodeAddr, "data", data)

	result, err := sendRequestGetResponse("POST", url, data, true)
	if err != nil {
		return result, fmt.Errorf("request failed: %v", err)
	}

	out, code, err := UnwrapResult(result)
	if err != nil {
		return out, fmt.Errorf("unwrap failed: %v", err)
	}

	if code != ErrNone {
		return out, fmt.Errorf("cleanup timeout failed: errCode=%d output=%s", code, out)
	}

	logf.Log.Info("CleanupTimeoutDevice succeeded", "output", out)

	return out, nil
}

// GetIscsiInitiatorName returns the node's iSCSI initiator IQN.
func GetIscsiInitiatorName(serverAddr string) (string, error) {
	logf.Log.Info("Executing getIscsiInitiatorName", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/getIscsiInitiatorName"
	return sendRequestGetResponse("POST", url, nil, false)
}

// GetNvmeHostNqn returns the node's NVMe host NQN.
func GetNvmeHostNqn(serverAddr string) (string, error) {
	logf.Log.Info("Executing getNvmeHostNqn", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/getNvmeHostNqn"
	return sendRequestGetResponse("POST", url, nil, false)
}

// IscsiadmDiscovery runs iscsiadm sendtargets discovery against a portal
// ("address:port").
func IscsiadmDiscovery(serverAddr string, portal string) (string, error) {
	data := Iscsi{Portal: portal}
	logf.Log.Info("Executing iscsiadmDiscovery", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/iscsiadmDiscovery"
	return sendRequestGetResponse("POST", url, data, false)
}

// IscsiadmLogin logs in to a discovered iSCSI target. A session that
// already exists (a login race) is reported as success by the agent, not
// an error.
func IscsiadmLogin(serverAddr string, targetIqn string, portal string) (string, error) {
	data := Iscsi{Portal: portal, TargetIqn: targetIqn}
	logf.Log.Info("Executing iscsiadmLogin", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/iscsiadmLogin"
	return sendRequestGetResponse("POST", url, data, false)
}

// IscsiadmRescan rescans one target's session for new or resized LUNs.
func IscsiadmRescan(serverAddr string, targetIqn string, portal string) (string, error) {
	data := Iscsi{Portal: portal, TargetIqn: targetIqn}
	logf.Log.Info("Executing iscsiadmRescan", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/iscsiadmRescan"
	return sendRequestGetResponse("POST", url, data, false)
}

// IscsiadmLogout logs out of an iSCSI target.
func IscsiadmLogout(serverAddr string, targetIqn string, portal string) (string, error) {
	data := Iscsi{Portal: portal, TargetIqn: targetIqn}
	logf.Log.Info("Executing iscsiadmLogout", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/iscsiadmLogout"
	return sendRequestGetResponse("POST", url, data, false)
}

// IscsiSessions lists active iSCSI sessions ("" when there are none).
func IscsiSessions(serverAddr string) (string, error) {
	logf.Log.Info("Executing iscsiSessions", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/iscsiSessions"
	return sendRequestGetResponse("POST", url, nil, false)
}

// IscsiSessionAttrs reads each active session's live recovery_tmo,
// noop_out_interval, noop_out_timeout and cmds_max, as repeated
// "SID=<n>" / `iscsiadm -S` dump / "ENDSID" blocks ("" when there are no
// sessions).
func IscsiSessionAttrs(serverAddr string) (string, error) {
	logf.Log.Info("Executing iscsiSessionAttrs", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/iscsiSessionAttrs"
	return sendRequestGetResponse("POST", url, nil, false)
}

// GetFcWwpns lists the node's Fibre Channel WWPNs, one per line, from
// online FC hosts only.
func GetFcWwpns(serverAddr string) (string, error) {
	logf.Log.Info("Executing getFcWwpns", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/getFcWwpns"
	return sendRequestGetResponse("POST", url, nil, false)
}

// ListFcRemotePorts lists every FC remote port the node can see, as
// "rport\tportName\tscsiTargetId\tscsiHost\tscsiChannel" lines -- resolve a
// target WWPN to the scsiHost/channel/target FcRescanHost's targeted scan
// takes.
func ListFcRemotePorts(serverAddr string) (string, error) {
	logf.Log.Info("Executing listFcRemotePorts", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/listFcRemotePorts"
	return sendRequestGetResponse("POST", url, nil, false)
}

// FcRescanHost triggers a rescan of one SCSI host, e.g. "host3". Pass
// channel/target/lun (resolved via ListFcRemotePorts) for a targeted scan,
// or empty strings for the bus-wide wildcard fallback.
func FcRescanHost(serverAddr, scsiHost, channel, target, lun string) (string, error) {
	data := FcHost{ScsiHost: scsiHost, Channel: channel, Target: target, Lun: lun}
	logf.Log.Info("Executing fcRescanHost", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/fcRescanHost"
	return sendRequestGetResponse("POST", url, data, false)
}

// GetDeviceWwid returns the wwid backing a block device (kernel name, e.g.
// "sdb" or "dm-3").
func GetDeviceWwid(serverAddr string, device string) (string, error) {
	data := BlockDeviceQuery{Device: device}
	logf.Log.Info("Executing getDeviceWwid", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/getDeviceWwid"
	return sendRequestGetResponse("POST", url, data, false)
}

// MultipathList lists every assembled dm-multipath map (`multipath -ll`).
func MultipathList(serverAddr string) (string, error) {
	logf.Log.Info("Executing multipathList", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/multipathList"
	return sendRequestGetResponse("POST", url, nil, false)
}

// MultipathStatus reports one multipath map's status (`multipath -l`).
// device may be a wwid or a map/device name.
func MultipathStatus(serverAddr string, device string) (string, error) {
	data := BlockDeviceQuery{Device: device}
	logf.Log.Info("Executing multipathStatus", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/multipathStatus"
	return sendRequestGetResponse("POST", url, data, false)
}

// ListDMDevices lists every /sys/block/dm-* device on the node, as
// "dm-N\tuuid\tname" lines -- the sysfs ground truth
// csi.sansymphony.datacore.com's own node plugin uses to find a wwid's
// multipath map (dm/uuid == "mpath-3<hex>") and to address it via
// multipathd (dm/name).
func ListDMDevices(serverAddr string) (string, error) {
	logf.Log.Info("Executing listDMDevices", "addr", serverAddr)
	url := "http://" + getAgentAddress(serverAddr) + "/listDMDevices"
	return sendRequestGetResponse("POST", url, nil, false)
}

// VfioDiskRequest is the request body for VfioBind and VfioUnbind.
type VfioDiskRequest struct {
	PciAddress string `json:"pciAddress"`
}

// VfioBind unbinds the NVMe device at pciAddress (e.g. "0000:32:00.0") from
// its current driver and binds it to vfio-pci, returning the "pcie://..."
// URI for DiskPool creation.
func VfioBind(serverAddr string, pciAddress string) (string, error) {
	data := VfioDiskRequest{PciAddress: pciAddress}
	logf.Log.Info("Binding NVMe disk to vfio-pci", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/vfiobind"
	return sendRequestGetResponse("POST", url, data, false)
}

// VfioUnbind reverses VfioBind, rebinding pciAddress to its normal driver.
func VfioUnbind(serverAddr string, pciAddress string) (string, error) {
	data := VfioDiskRequest{PciAddress: pciAddress}
	logf.Log.Info("Unbinding NVMe disk from vfio-pci", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/vfiounbind"
	return sendRequestGetResponse("POST", url, data, false)
}

// ResolveNvmePciDevice returns the "/dev/nvmeXnY" kernel block device for
// the NVMe controller at pciAddress, without binding/unbinding anything.
func ResolveNvmePciDevice(serverAddr string, pciAddress string) (string, error) {
	data := VfioDiskRequest{PciAddress: pciAddress}
	logf.Log.Info("Resolving NVMe PCI device", "addr", serverAddr, "data", data)
	url := "http://" + getAgentAddress(serverAddr) + "/resolvenvmepcidevice"
	return sendRequestGetResponse("POST", url, data, false)
}
