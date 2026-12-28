package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"k8s.io/klog/v2"
)

type NodeList struct {
	Nodes            []string `json:"nodes"`
	NetworkInterface string   `json:"networkInterface"`
}

// TargetConnection names a single remote service (e.g. one SAN array
// portal) this node should stop/start reaching, by destination address and
// port -- unlike NodeList's whole-node source-address blocking, this is
// scoped to one destination so other paths to the same or other targets are
// left untouched.
type TargetConnection struct {
	TargetIP   string `json:"targetIp"`
	TargetPort int    `json:"targetPort"`
}

// CsiSocketBridgeRequest starts or stops a TCP<->unix-socket proxy -- see
// StartCsiSocketBridge.
type CsiSocketBridgeRequest struct {
	SocketPath string `json:"socketPath"`
	Port       int    `json:"port"`
}

// FindMultipaths sets or restores multipath.conf's find_multipaths default
// -- see SetFindMultipaths.
type FindMultipaths struct {
	Value string `json:"value"`
}

type DiskPool struct {
	Disk string `json:"disk"`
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

type NetworkInterface struct {
	NetworkInterface string `json:"networkInterface"`
}

type DevLinkPort struct {
	DevLinkPort string `json:"devLinkPort"`
}

func homePage(w http.ResponseWriter, r *http.Request) {
	_, _ = fmt.Fprint(w, "Welcome home!\n")
}

type CmdList struct {
	Cmd string `json:"cmd"`
}

type KernelModule struct {
	Name           string `json:"name"`
	PersistentPath string `json:"persistentPath"`
}

type DmDevice struct {
	Device  string `json:"device"`
	Sectors uint64 `json:"sectors"`
}

var Version = "undefined"

const (
	InternalServerErrorCode      = 500
	UnprocessableEntityErrorCode = 422
	rpcGssdServiceName           = "rpc-gssd"
	dmsetupTimeout               = 30 * time.Second
)

type Command string

const (
	Start   Command = "start"
	Stop    Command = "stop"
	Restart Command = "restart"
)

func main() {
	// Following works when both glog & klog have been used
	// ignore errors - not much we can do here
	_ = flag.Set("logtostderr", "true")
	_ = flag.Set("alsologtostderr", "true")
	flag.Parse()

	klogFlags := flag.NewFlagSet("klog", flag.ExitOnError)
	klog.InitFlags(klogFlags)

	// Sync the glog and klog flags.
	flag.CommandLine.VisitAll(func(f1 *flag.Flag) {
		f2 := klogFlags.Lookup(f1.Name)
		if f2 != nil {
			value := f1.Value.String()
			// ignore errors - not much we can do here
			_ = f2.Value.Set(value)
		}
	})
	defer klog.Flush()
	klog.Info("Starting e2e agent, version: ", Version)
	if err := Setup(); err != nil {
		klog.Fatal(err)
		log.Fatal(err)
	}
	handleRequests()
}

func handleRequests() {
	podIP := os.Getenv("MY_POD_IP")
	restPort := os.Getenv("REST_PORT")
	router := mux.NewRouter().StrictSlash(true)
	router.HandleFunc("/", homePage)
	router.HandleFunc("/ungracefulReboot", ungracefulReboot).Methods("POST")
	router.HandleFunc("/gracefulReboot", gracefulReboot).Methods("POST")
	router.HandleFunc("/dropConnectionsFromNodes", dropConnectionsFromNodes).Methods("POST")
	router.HandleFunc("/acceptConnectionsFromNodes", acceptConnectionsFromNodes).Methods("POST")
	router.HandleFunc("/createFaultyDevice", createFaultyDevice).Methods("POST")
	router.HandleFunc("/deleteFaultyDevice", deleteFaultyDevice).Methods("POST")
	router.HandleFunc("/reloadDevice", reloadDevice).Methods("POST")
	router.HandleFunc("/devicecontrol", controlDevice).Methods("POST")
	router.HandleFunc("/killioengine", killIoEngine).Methods("POST")
	router.HandleFunc("/killCsiController", killCsiController).Methods("POST")
	router.HandleFunc("/killCsiNode", killCsiNode).Methods("POST")
	router.HandleFunc("/getdevicestate", getDeviceState).Methods("POST")
	router.HandleFunc("/gethostid", getHostID).Methods("POST")
	router.HandleFunc("/nvmeconnect", NvmeConnect).Methods("POST")
	router.HandleFunc("/nvmedisconnect", NvmeDisconnect).Methods("POST")
	router.HandleFunc("/nvmelist", NvmeList).Methods("POST")
	router.HandleFunc("/nvmelistsubsys", NvmeListSubSys).Methods("POST")
	router.HandleFunc("/nvmecontrollerattrs", NvmeControllerAttrs).Methods("POST")
	router.HandleFunc("/checksumdevice", ChecksumDevice).Methods("POST")
	router.HandleFunc("/fscheckdevice", FsCheckDevice).Methods("POST")
	router.HandleFunc("/xfscheckdevice", XFSCheckDevice).Methods("POST")
	router.HandleFunc("/fsfreezedevice", FsFreezeDevice).Methods("POST")
	router.HandleFunc("/fsunfreezedevice", FsUnfreezeDevice).Methods("POST")
	router.HandleFunc("/listdevice", ListDevice).Methods("POST")
	router.HandleFunc("/flushDiskWriteCache", flushDiskWriteCache).Methods("POST")
	router.HandleFunc("/zeroingdisk", ZeroingDisk).Methods("POST")
	router.HandleFunc("/parted", Parted).Methods("POST")
	router.HandleFunc("/findmnt", Findmnt).Methods("POST")
	router.HandleFunc("/lsblk", Lsblk).Methods("POST")
	router.HandleFunc("/dmesg", Dmesg).Methods("POST")
	router.HandleFunc("/syslog", Getsyslog).Methods("POST")
	router.HandleFunc("/listreservation", ListReservation).Methods("POST")
	router.HandleFunc("/smartctl", Smartctl).Methods("POST")
	router.HandleFunc("/nvmesmartlog", NvmeSmartLog).Methods("POST")
	router.HandleFunc("/nvmeerrorlog", NvmeErrorLog).Methods("POST")
	router.HandleFunc("/scsidebugcreate", ScsiDebugCreate).Methods("POST")
	router.HandleFunc("/scsidebugdelete", ScsiDebugDelete).Methods("POST")
	router.HandleFunc("/nvmeloopcreate", NvmeLoopCreate).Methods("POST")
	router.HandleFunc("/nvmeloopdelete", NvmeLoopDelete).Methods("POST")
	router.HandleFunc("/resolvenvmepcidevice", ResolveNvmePciDevice).Methods("POST")
	router.HandleFunc("/vfiobind", VfioBind).Methods("POST")
	router.HandleFunc("/vfiounbind", VfioUnbind).Methods("POST")
	router.HandleFunc("/nvmeconnectwithhostid", NvmeConnectWithHostId).Methods("POST")
	router.HandleFunc("/blkdiscard", BlkDiscard).Methods("POST")
	router.HandleFunc("/stats", GetStats).Methods("POST")
	router.HandleFunc("/cmp", Cmp).Methods("POST")
	router.HandleFunc("/hugepagezero", ZeroingHugePages).Methods("POST")
	router.HandleFunc("/dropIncomingTrafficOnNode", dropIncomingTrafficOnNode).Methods("POST")
	router.HandleFunc("/acceptIncomingTrafficOnNode", acceptIncomingTrafficOnNode).Methods("POST")
	router.HandleFunc("/dropConnectionToTarget", dropConnectionToTarget).Methods("POST")
	router.HandleFunc("/acceptConnectionToTarget", acceptConnectionToTarget).Methods("POST")
	router.HandleFunc("/startCsiSocketBridge", startCsiSocketBridge).Methods("POST")
	router.HandleFunc("/stopCsiSocketBridge", stopCsiSocketBridge).Methods("POST")
	router.HandleFunc("/setFindMultipaths", setFindMultipaths).Methods("POST")
	router.HandleFunc("/restoreMultipathConf", restoreMultipathConf).Methods("POST")
	router.HandleFunc("/loadKernelModule", LoadKernelModule).Methods("POST")
	router.HandleFunc("/unloadKernelModule", UnloadKernelModule).Methods("POST")
	router.HandleFunc("/getProcessID", GetProcessID).Methods("POST")
	router.HandleFunc("/isKernelModuleLoaded", IsKernelModuleLoaded).Methods("POST")
	router.HandleFunc("/isPackageInstalled", IsPackageInstalled).Methods("POST")
	router.HandleFunc("/isKernelModulePersistent", IsKernelModulePersistent).Methods("POST")
	router.HandleFunc("/configureNonPersistentHugePages", ConfigureNonPersistentHugePages).Methods("POST")
	router.HandleFunc("/isHugePagesPersistent", IsHugePagesPersistent).Methods("POST")
	router.HandleFunc("/isHugePagesConfigured", IsHugePagesConfigured).Methods("POST")
	router.HandleFunc("/restartService", RestartService).Methods("POST")
	router.HandleFunc("/startRpcGssdService", StartRpcGssdService).Methods("POST")
	router.HandleFunc("/stopRpcGssdService", StopRpcGssdService).Methods("POST")
	router.HandleFunc("/dm/createPassThrough", createPassThroughDevice).Methods("POST")
	router.HandleFunc("/dm/suspend", suspendDevice).Methods("POST")
	router.HandleFunc("/dm/resume", resumeDevice).Methods("POST")
	router.HandleFunc("/dm/remove", removeDevice).Methods("POST")
	router.HandleFunc("/dm/getDeviceSectors", getDeviceSizeInSectors).Methods("POST")

	//LVM
	router.HandleFunc("/lvmversion", LvmVersion).Methods("POST")
	router.HandleFunc("/lvmlistvg", LvmListVg).Methods("POST")
	router.HandleFunc("/lvmlistpv", LvmListPv).Methods("POST")
	router.HandleFunc("/lvmcreatepv", LvmCreatePv).Methods("POST")
	router.HandleFunc("/lvmcreatevg", LvmCreateVg).Methods("POST")
	router.HandleFunc("/lvmremovepv", LvmRemovePv).Methods("POST")
	router.HandleFunc("/lvmremovevg", LvmRemoveVg).Methods("POST")
	router.HandleFunc("/lvmthinpoolautoextendthreshold", LvmThinPoolAutoExtendThreshold).Methods("POST")
	router.HandleFunc("/lvmthinpoolautoextendpercent", LvmThinPoolAutoExtendPercent).Methods("POST")
	router.HandleFunc("/lvmlvchangemonitor", LvmLvChangeMonitor).Methods("POST")
	router.HandleFunc("/lvmlvremovethinpool", LvmLvRemoveThinPool).Methods("POST")
	//loop device
	router.HandleFunc("/createloopdevice", CreateLoopDevice).Methods("POST")
	router.HandleFunc("/deleteloopdevice", DeleteLoopDevice).Methods("POST")
	//ZFS
	router.HandleFunc("/zfsversion", ZfsVersion).Methods("POST")
	router.HandleFunc("/zfslistpool", ZfsListPool).Methods("POST")
	router.HandleFunc("/zfscreatepool", ZfsCreatePool).Methods("POST")
	router.HandleFunc("/zfsdestroypool", ZfsDestroyPool).Methods("POST")
	//localPV
	router.HandleFunc("/createhostpathdisk", CreateHostPathDisk).Methods("POST")
	router.HandleFunc("/removehostpathdisk", RemoveHostPathDisk).Methods("POST")
	//RDMA
	router.HandleFunc("/listrdmadevice", ListRdmaDevice).Methods("POST")
	router.HandleFunc("/createrdmadevice", CreateRdmaDevice).Methods("POST")
	router.HandleFunc("/deleterdmadevice", DeleteRdmaDevice).Methods("POST")
	router.HandleFunc("/enablenetworkinterface", EnableNetworkInterface).Methods("POST")
	router.HandleFunc("/disablenetworkinterface", DisableNetworkInterface).Methods("POST")
	router.HandleFunc("/enabledevlink", EnableDevLink).Methods("POST")
	router.HandleFunc("/disabledevlink", DisableDevLink).Methods("POST")
	router.HandleFunc("/listdevlink", ListDevLink).Methods("POST")
	//iSCSI / NVMe host identity
	router.HandleFunc("/getIscsiInitiatorName", GetIscsiInitiatorName).Methods("POST")
	router.HandleFunc("/getNvmeHostNqn", GetNvmeHostNqn).Methods("POST")
	router.HandleFunc("/iscsiadmDiscovery", IscsiadmDiscovery).Methods("POST")
	router.HandleFunc("/iscsiadmLogin", IscsiadmLogin).Methods("POST")
	router.HandleFunc("/iscsiadmLogout", IscsiadmLogout).Methods("POST")
	router.HandleFunc("/iscsiadmRescan", IscsiadmRescan).Methods("POST")
	router.HandleFunc("/iscsiSessions", IscsiSessions).Methods("POST")
	router.HandleFunc("/iscsiSessionAttrs", IscsiSessionAttrs).Methods("POST")
	//Fibre Channel
	router.HandleFunc("/getFcWwpns", GetFcWwpns).Methods("POST")
	router.HandleFunc("/listFcRemotePorts", ListFcRemotePorts).Methods("POST")
	router.HandleFunc("/fcRescanHost", FcRescanHost).Methods("POST")
	//multipath
	router.HandleFunc("/getDeviceWwid", GetDeviceWwid).Methods("POST")
	router.HandleFunc("/multipathList", MultipathList).Methods("POST")
	router.HandleFunc("/multipathStatus", MultipathStatus).Methods("POST")
	router.HandleFunc("/listDMDevices", ListDMDevices).Methods("POST")
	log.Fatal(http.ListenAndServe(podIP+":"+restPort, router))
}

func ungracefulReboot(w http.ResponseWriter, r *http.Request) {
	go func() {
		if err := UngracefulReboot(); err != nil {
			klog.Info(err)
		}
	}()
}

func gracefulReboot(w http.ResponseWriter, r *http.Request) {
	klog.Info("Graceful reboots are not yet supported")
	_, _ = fmt.Fprint(w, "Graceful reboots are not yet supported")
}

func dropConnectionsFromNodes(w http.ResponseWriter, r *http.Request) {
	var list NodeList
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&list); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Dropping connection from nodes ", list.Nodes, list.NetworkInterface)
	if err := DropConnectionsFromNodes(list.Nodes, list.NetworkInterface); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to drop connection from nodes:", list.Nodes, "Error: ", err)
		return
	}
	klog.Info("Successfully stopped network services")
}

func acceptConnectionsFromNodes(w http.ResponseWriter, r *http.Request) {
	var list NodeList
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&list); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Accept connection from nodes ", list.Nodes, list.NetworkInterface)
	err := AcceptConnectionsFromNodes(list.Nodes, list.NetworkInterface)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to accept connection from nodes:", list.Nodes, "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, "Successfully started network services\n")
	klog.Info("Successfully started network services")
}

func dropIncomingTrafficOnNode(w http.ResponseWriter, r *http.Request) {

	klog.Info("Dropping incoming traffic on node")
	if err := DropIncomingTrafficOnNode(); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to drop incoming traffic from node", "Error: ", err)
		return
	}
	klog.Info("Successfully stopped network services")
}

func acceptIncomingTrafficOnNode(w http.ResponseWriter, r *http.Request) {
	klog.Info("Accept incoming traffic on node ")
	err := AcceptIncomingTrafficOnNode()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to accept incoming traffic on node", "Error: ", err)
		return
	}
	klog.Info("Successfully started network services")
}

func dropConnectionToTarget(w http.ResponseWriter, r *http.Request) {
	var target TargetConnection
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&target); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Dropping connection to target ", target.TargetIP, target.TargetPort)
	if err := DropConnectionToTarget(target.TargetIP, target.TargetPort); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to drop connection to target:", target.TargetIP, "Error: ", err)
		return
	}
	klog.Info("Successfully dropped connection to target")
}

func acceptConnectionToTarget(w http.ResponseWriter, r *http.Request) {
	var target TargetConnection
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&target); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Accepting connection to target ", target.TargetIP, target.TargetPort)
	if err := AcceptConnectionToTarget(target.TargetIP, target.TargetPort); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to accept connection to target:", target.TargetIP, "Error: ", err)
		return
	}
	klog.Info("Successfully accepted connection to target")
}

func startCsiSocketBridge(w http.ResponseWriter, r *http.Request) {
	var req CsiSocketBridgeRequest
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if err := StartCsiSocketBridge(req.SocketPath, req.Port); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to start CSI socket bridge on port ", req.Port, " Error: ", err)
		return
	}
}

func stopCsiSocketBridge(w http.ResponseWriter, r *http.Request) {
	var req CsiSocketBridgeRequest
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	StopCsiSocketBridge(req.Port)
}

func setFindMultipaths(w http.ResponseWriter, r *http.Request) {
	var req FindMultipaths
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Setting find_multipaths to ", req.Value)
	if err := SetFindMultipaths(req.Value); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to set find_multipaths to ", req.Value, " Error: ", err)
		return
	}
}

func restoreMultipathConf(w http.ResponseWriter, r *http.Request) {
	klog.Info("Restoring multipath.conf")
	if err := RestoreMultipathConf(); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to restore multipath.conf, Error: ", err)
		return
	}
}

func LoadKernelModule(w http.ResponseWriter, r *http.Request) {
	var module KernelModule
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&module); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Loading kernel module ", module.Name)
	params := fmt.Sprintf("chroot /host ; /sbin/modprobe -d /host %s ; echo $?", module.Name)
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to load kernel module:", module, "Error: ", err)
		return
	}
	klog.Info("Successfully loaded kernel module", module.Name)
	WrapResult(output, ErrNone, w)
}

func UnloadKernelModule(w http.ResponseWriter, r *http.Request) {
	var module KernelModule
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&module); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Unloading kernel module ", module.Name)
	params := fmt.Sprintf("chroot /host ; /sbin/modprobe -r -d /host %s ; echo $?", module.Name)
	klog.Info("Unloading kernel module")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to unload kernel module:", module, "Error: ", err)
		return
	}
	klog.Info("Successfully unloaded kernel module", module.Name)
	WrapResult(output, ErrNone, w)
}

func IsKernelModuleLoaded(w http.ResponseWriter, r *http.Request) {
	var module KernelModule
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&module); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Checking if module is loaded ", module)
	params := fmt.Sprintf("lsmod | grep -w '^%s' | wc -l", module.Name)
	klog.Info("Checking if module is loaded")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to check if module is loaded:", module, "Error: ", err)
		return
	}
	klog.Info("Successfully checked if module is loaded")
	WrapResult(output, ErrNone, w)
}

func IsPackageInstalled(w http.ResponseWriter, r *http.Request) {
	var packageName string
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&packageName); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Checking if package is installed ", packageName)
	params := fmt.Sprintf("nsenter --mount=/proc/1/ns/mnt dpkg -s %s >/dev/null 2>&1 && echo 0 || echo 1", packageName)
	klog.Info("Checking if package is installed")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to check if package is installed:", packageName, "Error: ", err)
		return
	}
	klog.Info("Successfully checked if package is installed")
	WrapResult(output, ErrNone, w)
}

func IsKernelModulePersistent(w http.ResponseWriter, r *http.Request) {
	var module KernelModule
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&module); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Checking if module is persistent ", module)
	params := fmt.Sprintf(
		"if [ -f /host%s ]; then "+
			"grep -w '^%s$' /host%s | wc -l; "+
			"else "+
			"echo 0; "+
			"fi",
		module.PersistentPath,
		module.Name,
		module.PersistentPath,
	)
	klog.Info("Checking if module is persistent")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to check if module is persistent:", module, "Error: ", err)
		return
	}
	klog.Info("Successfully checked if module is persistent")
	WrapResult(output, ErrNone, w)
}

func ConfigureNonPersistentHugePages(w http.ResponseWriter, r *http.Request) {
	params := "echo 1024 > /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages; echo $?"
	klog.Info("Configuring non-persistent hugepages")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to configure non-persistent hugepages", "Error: ", err)
		return
	}
	klog.Info("Successfully configured non-persistent hugepages")
	WrapResult(output, ErrNone, w)
}

func IsHugePagesConfigured(w http.ResponseWriter, r *http.Request) {
	params := "cat /sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages"
	klog.Info("Checking if hugepages are configured")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to check if hugepages are configured", "Error: ", err)
		return
	}
	klog.Info("Successfully checked if hugepages are configured")
	WrapResult(output, ErrNone, w)
}

func IsHugePagesPersistent(w http.ResponseWriter, r *http.Request) {
	params := `grep -h -E '^vm\.nr_hugepages' /host/etc/sysctl.conf /host/etc/sysctl.d/*.conf 2>/dev/null | awk -F'=' '{gsub(/ /,"",$2); print $2}' | tail -n1 || echo 0`
	klog.Info("Checking if hugepages are persistent")
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to check if hugepages are persistent", "Error: ", err)
		return
	}
	klog.Info("Successfully checked if hugepages are persistent")
	WrapResult(output, ErrNone, w)
}

func RestartService(w http.ResponseWriter, r *http.Request) {
	d := json.NewDecoder(r.Body)
	var service string
	if err := d.Decode(&service); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	klog.Info("Restarting service ", service)
	output, err := runSystemctlCommand(service, Restart)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to restart service:", service, "Error: ", err)
		return
	}
	klog.Info("Successfully restarted service", service)
	WrapResult(output, ErrNone, w)
}

func StartRpcGssdService(w http.ResponseWriter, r *http.Request) {
	klog.Info("Starting service ", rpcGssdServiceName)
	output, err := runSystemctlCommand(rpcGssdServiceName, Start)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to start service:", rpcGssdServiceName, "Error: ", err)
		return
	}
	klog.Info("Successfully started service", rpcGssdServiceName)
	WrapResult(output, ErrNone, w)
}

func StopRpcGssdService(w http.ResponseWriter, r *http.Request) {
	klog.Info("Stopping service ", rpcGssdServiceName)
	output, err := runSystemctlCommand(rpcGssdServiceName, Stop)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to stop service:", rpcGssdServiceName, "Error: ", err)
		return
	}
	klog.Info("Successfully stopped service", rpcGssdServiceName)
	WrapResult(output, ErrNone, w)
}

func runSystemctlCommand(service string, command Command) (string, error) {
	params := fmt.Sprintf("nsenter --target 1 --mount --uts --ipc --net --pid -- systemctl %s %s ; echo $?", command, service)
	klog.Info("Executing command ", params, " on service ", service)
	output, err := bashLocal(params)
	if err != nil {
		klog.Error("failed to execute command:", params, " on service:", service, "Error: ", err)
		return output, err
	}
	klog.Info("Successfully executed command ", params, " on service ", service)
	return output, nil
}

func GetProcessID(w http.ResponseWriter, r *http.Request) {
	d := json.NewDecoder(r.Body)
	var process string
	if err := d.Decode(&process); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	params := fmt.Sprintf("pidof %s", process)
	klog.Info("Retrieving process ID for ", process)
	output, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to retrieve process ID for:", process, "Error: ", err)
		return
	}
	klog.Info("Successfully retrieved process ID")
	WrapResult(output, ErrNone, w)
}

func createFaultyDevice(w http.ResponseWriter, r *http.Request) {

	var device Device

	// Decode request
	if err := json.NewDecoder(r.Body).Decode(&device); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	// Resolve symlink
	backing, err := filepath.EvalSymlinks(device.Device)
	if err != nil {
		klog.Error("symlink resolve failed:", err)
		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	// Prepare DM table
	table := strings.ReplaceAll(device.Table, device.Device, backing)
	dmName := filepath.Base(backing) + "-faulty"

	klog.Infof("Creating faulty device: %s", dmName)

	// Execute dmsetup
	cmd := exec.Command(
		"chroot", "/host",
		"dmsetup", "--noudevsync",
		"create", dmName,
		"--table", table,
	)

	cmd.Stdin = nil

	out, err := cmd.CombinedOutput()
	if err != nil {
		klog.Error("dmsetup create failed:", string(out))
		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	devicePath := "/dev/mapper/" + dmName

	klog.Infof("Created faulty device: %s (%s)", dmName, devicePath)

	WrapResult(devicePath, ErrNone, w)
}

func deleteFaultyDevice(w http.ResponseWriter, r *http.Request) {
	var device Device

	if err := json.NewDecoder(r.Body).Decode(&device); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	resolved, err := filepath.EvalSymlinks(device.Device)
	if err != nil {
		klog.Error("resolve failed:", err)
		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	base := filepath.Base(resolved)
	dmName := base + "-faulty"

	klog.Infof("Removing DM device: %s", dmName)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		"chroot", "/host",
		"dmsetup", "remove", "--retry",
		dmName,
	)

	out, err := cmd.CombinedOutput()

	// Timeout handling
	if ctx.Err() == context.DeadlineExceeded {

		// Check if device actually disappeared
		if _, statErr := os.Stat("/host/dev/mapper/" + dmName); os.IsNotExist(statErr) {

			klog.Warning("dm device removed:", dmName)

			WrapResult("removed "+dmName, ErrNone, w)
			return
		}

		msg := "dmsetup hung and device still exists"
		klog.Error(msg)

		WrapResult(msg, ErrExecFailed, w)
		return
	}

	// check if dmsetup returned error
	if err != nil {

		if strings.Contains(string(out), "No such device") {

			klog.Info("Device already removed:", dmName)

			WrapResult("already removed "+dmName, ErrNone, w)
			return
		}

		klog.Error("dmsetup remove failed:", string(out))

		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	klog.Infof("Removed faulty device: %s", dmName)

	WrapResult("removed "+dmName, ErrNone, w)
}

func controlDevice(w http.ResponseWriter, r *http.Request) {
	var device ControlledDevice
	var err error
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if len(device.Device) == 0 {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device passed")
		klog.Error("no device passed")
		return
	}
	if device.State != "offline" && device.State != "running" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "invalid state")
		klog.Error("invalid state")
		return
	}

	// device link which e2e-agent will receive will be like /disk/by-id/scsi-0HC_Volume_29805493 or sdb
	device.Device = fmt.Sprintf("/dev/%s", device.Device)
	klog.Info("Resolving device ", device.Device)
	if device.Device, err = filepath.EvalSymlinks(device.Device); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to get disk name for dev link:", device.Device, "Error: ", err)
		return
	}
	symLink := strings.Split(device.Device, "/")
	device.Device = symLink[len(symLink)-1]

	klog.Info("Successfully got device name ", device.Device)
	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "echo " + device.State + " > /host/sys/block/" + device.Device + "/device/state"
	klog.Info("running command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to run command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func killIoEngine(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "MS=$(pidof io-engine) && kill -9 $MS"

	klog.Info("kill io engine")
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to run command ", params[1], "Error", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func killCsiController(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "MS=$(pidof csi-controller) && date && kill -9 $MS"

	klog.Info("kill csi-controller engine")
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to run command ", params[1], "Error", err)
		return
	}
	klog.Info(string(output))
	WrapResult(string(output), ErrNone, w)
}

func killCsiNode(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "MS=$(pidof csi-node) && date && kill -9 $MS"

	klog.Info("kill csi-node")
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to run command ", params[1], "Error", err)
		return
	}
	klog.Info(string(output))
	WrapResult(string(output), ErrNone, w)
}

func getDeviceState(w http.ResponseWriter, r *http.Request) {
	var disk DiskPool
	var err error
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&disk); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if disk.Disk == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no disk pool passed")
		klog.Error("no disk pool passed")
		return
	}
	disk.Disk = fmt.Sprintf("/dev/%s", disk.Disk)
	klog.Info("Resolving device ", disk.Disk)
	if disk.Disk, err = filepath.EvalSymlinks(disk.Disk); err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to get disk name for dev link:", disk.Disk, "Error: ", err)
		return
	}
	symLink := strings.Split(disk.Disk, "/")
	disk.Disk = symLink[len(symLink)-1]

	klog.Info("Successfully got device name ", disk.Disk)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "cat /sys/block/" + disk.Disk + "/device/state"
	klog.Info("running command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to run command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func getHostID(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "cat /sys/class/dmi/id/product_uuid"
	klog.Info("running command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to run command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, strings.TrimSpace(string(output)))
	klog.Info(strings.TrimSpace(string(output)))
}

func NvmeConnect(w http.ResponseWriter, r *http.Request) {
	var nvme Nvme
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&nvme); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if nvme.TargetIp == "" || nvme.Nqn == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no nvme target or nqn passed")
		klog.Error("no nvme target or nqn passed")
		return
	}

	cmdStr := "bash"
	params[0] = "-c"
	if nvme.HostNqn == "" {
		params[1] = fmt.Sprintf("nvme connect -a %s -t tcp -s 8420 -n %s", nvme.TargetIp, nvme.Nqn)
	} else if nvme.HostId != "" {
		params[1] = fmt.Sprintf("nvme connect -a %s -t tcp -s 8420 -n %s -q %s -I %s", nvme.TargetIp, nvme.Nqn, nvme.HostNqn, nvme.HostId)
	} else {
		params[1] = fmt.Sprintf("nvme connect -a %s -t tcp -s 8420 -n %s -q %s", nvme.TargetIp, nvme.Nqn, nvme.HostNqn)
	}
	klog.Info("running command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func NvmeDisconnect(w http.ResponseWriter, r *http.Request) {
	var nvme Nvme
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&nvme); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if nvme.Nqn == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no nvme nqn passed")
		klog.Error("no nvme nqn passed")
		return
	}

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = fmt.Sprintf("nvme disconnect -n %s", nvme.Nqn)
	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func NvmeList(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "nvme list --output-format=json"

	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func NvmeListSubSys(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "nvme list-subsys --output-format=json"

	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

// NvmeControllerAttrs reads each local NVMe/TCP controller's live kernel
// connect-option attributes from /sys/class/nvme/nvmeX/, as
// "nvmeX.attr=value" lines -- "nvme list-subsys" reports topology (name,
// transport, address, state) but not ctrl_loss_tmo, reconnect_delay, kato
// (keep_alive_tmo) or queue_count, which have no CLI equivalent and are
// only readable from sysfs.
func NvmeControllerAttrs(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = `for c in /sys/class/nvme/nvme*; do
  [ -d "$c" ] || continue
  n=$(basename "$c")
  for f in state ctrl_loss_tmo reconnect_delay kato queue_count address subsysnqn hostnqn cntlid; do
    [ -f "$c/$f" ] && echo "$n.$f=$(cat "$c/$f" 2>/dev/null)"
  done
done`

	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func ChecksumDevice(w http.ResponseWriter, r *http.Request) {
	var device Device
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Running cksum on device, data: %v", device)
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = fmt.Sprintf("cksum %s", device.DevicePath)

	klog.Info("executing command", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

// Executes bash command on the node and returns value to caller function
func bashLocal(command string) (string, error) {
	var cmd *exec.Cmd
	klog.Info("executing command ", command)
	cmd = exec.Command("bash", []string{"-c", command}...)
	output, err := cmd.CombinedOutput()
	outputString := strings.TrimSpace(string(output))
	if err != nil {
		klog.Error("failed to execute command ", command, "Error: ", err)
		return outputString, fmt.Errorf("run failed, cmd={%s}, error={%v}, output={%s}", cmd, err, string(outputString))
	}
	return outputString, err
}

func freeLoopDevice() (string, error) {
	params := "losetup -f"
	return bashLocal(params)
}

func setupLoopDevice(loDevice string, offset string, devicePath string) (string, error) {
	// offset is modified from 5M to 4M due to metadat layout modification
	params := fmt.Sprintf("losetup -o 4M %s %s", loDevice, devicePath)
	return bashLocal(params)
}

func detachLoopDevice(loDevice string) (string, error) {
	params := fmt.Sprintf("losetup -d %s", loDevice)
	return bashLocal(params)
}

func FsCheckDevice(w http.ResponseWriter, r *http.Request) {
	var device Device
	var params string

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Running fsck on device, data: %v", device)
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no loop device passed")
		klog.Error("no loop device passed")
		return
	}
	if device.FsType == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no fsType passed")
		klog.Error("no fsType passed")
		return
	}

	loDevice, err := freeLoopDevice()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to get free loop device ", loDevice, "Error: ", err)
		return
	}
	_, err = setupLoopDevice(loDevice, "5M", device.DevicePath)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to setup loop device for", device.DevicePath, "Error: ", err)
		return
	}

	//nolint:staticcheck // QF1003: if-chain kept for simplicity with few filesystem types
	if device.FsType == "ext4" {
		params = fmt.Sprintf("echo $(fsck -n -f %s; echo $?)", loDevice)
	} else if device.FsType == "xfs" {
		params = fmt.Sprintf("echo $(xfs_repair -n %s; echo $?)", loDevice)
	} else if device.FsType == "btrfs" {
		params = fmt.Sprintf("echo $(btrfs check --readonly %s; echo $?)", loDevice)
	} else {
		klog.Error("not a supported filesystem for fscheck", device.FsType, "Error: ", device.FsType)
		return
	}

	outputString, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)

	_, err = detachLoopDevice(loDevice)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to setup loop device for", device.DevicePath, "Error: ", err)
		return
	}
	WrapResult(outputString, ErrNone, w)
}

func createTempDir() (string, error) {
	params := "mktemp -d"
	return bashLocal(params)
}

// This function mounts the xfs device on a temporary directory
//
//	and unmounts the directory
//
// This step is needed to replay metadata from log
func XFSCheckDevice(w http.ResponseWriter, r *http.Request) {
	var device Device
	var params string

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("device data: %v", device)
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no loop device passed")
		klog.Error("no loop device passed")
		return
	}
	if device.FsType == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no fsType passed")
		klog.Error("no fsType passed")
		return
	}

	tmpDir, err := createTempDir()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to create temporary directory", "Error: ", err)
		return
	}

	if device.FsType == "xfs" {
		params = fmt.Sprintf("mount %s %s -t xfs; echo $?", device.DevicePath, tmpDir)
	} else {
		klog.Error("not a supported filesystem for fscheck", device.FsType, "Error: ", device.FsType)
		return
	}

	outputString, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)

	if device.FsType == "xfs" {
		params = fmt.Sprintf("umount %s; echo $?", tmpDir)
	} else {
		klog.Error("not a supported filesystem for fscheck", device.FsType, "Error: ", device.FsType)
		return
	}

	outputString, err = bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)

	if device.FsType == "xfs" {
		params = fmt.Sprintf("rm -rf %s; echo $?", tmpDir)
	} else {
		klog.Error("not a supported filesystem for fscheck", device.FsType, "Error: ", device.FsType)
		return
	}

	outputString, err = bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)

	if device.FsType == "xfs" {
		params = fmt.Sprintf("echo $(xfs_repair -n %s; echo $?)", device.DevicePath)
	} else {
		klog.Error("not a supported filesystem for fscheck", device.FsType, "Error: ", device.FsType)
		return
	}

	outputString, err = bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)
	WrapResult(outputString, ErrNone, w)
}

func listMountPoint(devicePath string) (string, error) {
	nvmeName := strings.TrimPrefix(devicePath, "/dev/")
	params := fmt.Sprintf("lsblk -fa|grep %s|awk '{print $NF}'", nvmeName)
	return bashLocal(params)
}

func FsFreezeDevice(w http.ResponseWriter, r *http.Request) {
	var device Device
	var params string

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Running fs freeze on device, data: %v", device)
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}

	mountPath, err := listMountPoint(device.DevicePath)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to list mountpoint for ", device.DevicePath, "Error: ", err)
		return
	}

	params = fmt.Sprintf("echo $(fsfreeze -f %s; echo $?)", mountPath)
	outputString, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)
	WrapResult(outputString, ErrNone, w)
}

func FsUnfreezeDevice(w http.ResponseWriter, r *http.Request) {
	var device Device
	var params string

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Running fs unfreeze on device, data: %v", device)
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}

	mountPath, err := listMountPoint(device.DevicePath)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to list mountpoint for ", device.DevicePath, "Error: ", err)
		return
	}

	params = fmt.Sprintf("echo $(fsfreeze -u %s; echo $?)", mountPath)
	outputString, err := bashLocal(params)
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params, "Error: ", err)
		return
	}
	klog.Info(outputString)
	WrapResult(outputString, ErrNone, w)
}

func ListDevice(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "ls /dev/"
	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
}

func flushDiskWriteCache(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "sync"
	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		klog.Error("failed to execute command ", params[1], "Error: ", err)
		WrapResult(fmt.Sprintf("failed to execute: %s, got error: %v", params[1], err), ErrJsonEncode, w)
		return
	}
	klog.Info(string(output))
	WrapResult(string(output), ErrNone, w)
}

func ZeroingDisk(w http.ResponseWriter, r *http.Request) {
	var disk Disk
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&disk); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if disk.Device == "" || disk.SeekParam == "" || disk.BlockSizeParam == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device or seek or block param passed")
		klog.Error("no device or seek or block param passed")
		return
	}

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = fmt.Sprintf("dd if=/dev/zero of=/host%s count=1 oflag=direct %s %s && sync",
		disk.Device,
		disk.SeekParam,
		disk.BlockSizeParam,
	)
	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func ZeroingHugePages(w http.ResponseWriter, r *http.Request) {
	params := make([]string, 2)
	cmdStr := "bash"
	params[0] = "-c"
	params[1] = "echo 0 | sudo tee /proc/sys/vm/nr_hugepages"

	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		klog.Error("failed to execute command ", params[1], "Error", err)
		msg := fmt.Sprintf("failed to execute command %s, err: %v", params[1], err)
		WrapResult(msg, ErrGeneral, w)
		return
	}
	klog.Info(string(output))
	WrapResult(string(output), ErrNone, w)
}

func Parted(w http.ResponseWriter, r *http.Request) {
	var cmdline CmdList
	var cmd *exec.Cmd
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&cmdline); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if len(cmdline.Cmd) == 0 {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no command passed")
		klog.Error("no command passed")
		return
	}

	cmdArgs := strings.Split(cmdline.Cmd, " ")
	klog.Info("executing command ", cmdArgs)
	cmd = exec.Command("parted", cmdArgs...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command", cmdArgs, "Error: ", err)
	} else {
		_, _ = fmt.Fprint(w, string(output))
		klog.Info(string(output))
	}
}

func bashit(command string, w http.ResponseWriter, r *http.Request) {
	var cmd *exec.Cmd
	klog.Info("executing command ", command)
	cmd = exec.Command("bash", []string{"-c", command}...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", command, "Error", err)
	} else {
		_, _ = fmt.Fprint(w, string(output))
		klog.Info(string(output))
	}
}

// bashitHost runs command via nsenter in the host's mount namespace, since
// the container has no /lib/modules for the running host kernel.
func bashitHost(command string, w http.ResponseWriter, r *http.Request) {
	cmd := exec.Command("nsenter", "--mount=/proc/1/ns/mnt", "--", "bash", "-c", command)
	klog.Info("executing command on host ", command)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, string(output)+err.Error())
		klog.Error("failed to execute command on host ", command, "Error", err)
	} else {
		_, _ = fmt.Fprint(w, string(output))
		klog.Info(string(output))
	}
}

func Findmnt(w http.ResponseWriter, r *http.Request) {
	bashit("findmnt --json", w, r)
}

// Lsblk runs lsblk with an explicit column list that includes TRAN, which
// the default columns omit.
func Lsblk(w http.ResponseWriter, r *http.Request) {
	bashit("lsblk --json -o NAME,MAJ:MIN,RM,SIZE,RO,TYPE,MOUNTPOINT,TRAN", w, r)
}

func Dmesg(w http.ResponseWriter, r *http.Request) {
	bashit("dmesg -T", w, r)
}

func Getsyslog(w http.ResponseWriter, r *http.Request) {
	bashit("cat /host/var/log/syslog", w, r)
}

func ListReservation(w http.ResponseWriter, r *http.Request) {
	var device Device
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}
	cmd := fmt.Sprintf("nvme resv-report %s -c 1 --output-format=json", device.DevicePath)
	bashit(cmd, w, r)
}

// Smartctl runs `smartctl -a -j <device>` for ground-truth SMART values.
// Output is always written even on a non-zero exit, since smartctl uses
// that to report the SMART self-test verdict, not just command failure.
func Smartctl(w http.ResponseWriter, r *http.Request) {
	var device Device
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}
	cmdStr := "bash"
	params := []string{"-c", fmt.Sprintf("smartctl -a -j %s", device.DevicePath)}
	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, _ := cmd.CombinedOutput()
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

// NvmeSmartLog runs `nvme smart-log <device> -o json` ground truth for NVMe
// disks (kernel-attached or VFIO/pcie).
func NvmeSmartLog(w http.ResponseWriter, r *http.Request) {
	var device Device
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}
	cmd := fmt.Sprintf("nvme smart-log %s -o json", device.DevicePath)
	bashit(cmd, w, r)
}

// NvmeErrorLog runs `nvme error-log <device> -o json` ground truth for NVMe
// disks (kernel-attached or VFIO/pcie).
func NvmeErrorLog(w http.ResponseWriter, r *http.Request) {
	var device Device
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&device); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if device.DevicePath == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device path passed")
		klog.Error("no device path passed")
		return
	}
	cmd := fmt.Sprintf("nvme error-log %s -o json", device.DevicePath)
	bashit(cmd, w, r)
}

// ScsiDebugDisk is the request body for /scsidebugcreate.
type ScsiDebugDisk struct {
	SizeMB int `json:"sizeMB"`
}

// ScsiDebugCreate loads the scsi_debug module to create a virtual SCSI/SAS
// disk and writes back a persistent "/dev/disk/by-id/..." devlink for it,
// since the DiskPool CRD controller rejects a raw device path. Only one
// such disk is supported per node at a time.
func ScsiDebugCreate(w http.ResponseWriter, r *http.Request) {
	var req ScsiDebugDisk
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	sizeMB := req.SizeMB
	if sizeMB <= 0 {
		sizeMB = 8
	}
	cmd := fmt.Sprintf(`
set -e
# force a clean slate: modprobe is a no-op on an already-loaded module, so
# a stale module left behind by a prior delete would silently skip creating
# a new device (add_host=1 never re-triggers)
modprobe -r scsi_debug 2>/dev/null || true
modprobe scsi_debug dev_size_mb=%d num_tgts=1 add_host=1
sleep 1
udevadm settle 2>/dev/null || true
for d in /sys/block/sd*; do
  vendor=$(cat "$d/device/vendor" 2>/dev/null | tr -d '[:space:]')
  model=$(cat "$d/device/model" 2>/dev/null | tr -d '[:space:]')
  if [ "$vendor" = "Linux" ] && [ "$model" = "scsi_debug" ]; then
    dev="/dev/$(basename "$d")"
    for link in /dev/disk/by-id/*; do
      [ -e "$link" ] || continue
      if [ "$(readlink -f "$link")" = "$(readlink -f "$dev")" ]; then
        echo "$link"
        exit 0
      fi
    done
    echo "$dev"
  fi
done
`, sizeMB)
	bashitHost(cmd, w, r)
}

// ScsiDebugDelete removes the virtual disk created by ScsiDebugCreate,
// force-deleting it via sysfs first since `modprobe -r` alone refuses
// while the device is still held open (e.g. by an imported pool).
func ScsiDebugDelete(w http.ResponseWriter, r *http.Request) {
	cmd := `
for d in /sys/block/sd*; do
  vendor=$(cat "$d/device/vendor" 2>/dev/null | tr -d '[:space:]')
  model=$(cat "$d/device/model" 2>/dev/null | tr -d '[:space:]')
  if [ "$vendor" = "Linux" ] && [ "$model" = "scsi_debug" ]; then
    echo 1 > "$d/device/delete"
  fi
done
# the sysfs delete above is async, so retry the unload rather than race it
udevadm settle 2>/dev/null || true
for i in 1 2 3 4 5; do
  if modprobe -r scsi_debug 2>/dev/null; then
    break
  fi
  sleep 1
done
`
	bashitHost(cmd, w, r)
}

// NvmeLoopDisk is the request body for /nvmeloopcreate and /nvmeloopdelete.
// SubsysName doubles as the NVMe subsystem's NQN, so it must be unique per
// concurrently-active virtual disk on the node.
type NvmeLoopDisk struct {
	SubsysName string `json:"subsysName"`
	SizeMB     int    `json:"sizeMB"`
	Model      string `json:"model,omitempty"`
	Serial     string `json:"serial,omitempty"`
}

// nvmeLoopPortID is the single nvmet "loop" port shared by every virtual
// NVMe disk on a node: configfs requires port directory names to parse as a
// numeric port ID, unlike subsystem names, and a single port can expose any
// number of subsystems via symlinks, so there is no need for one per disk.
const nvmeLoopPortID = "1"

// NvmeLoopCreate sets up an NVMe-oF loopback target (nvmet+nvme-loop)
// backed by a sparse file, giving a real "/dev/nvmeXnY" without physical
// NVMe hardware, and writes back a persistent "/dev/disk/by-id/..." devlink
// for it, since the DiskPool CRD controller rejects a raw device path.
func NvmeLoopCreate(w http.ResponseWriter, r *http.Request) {
	var req NvmeLoopDisk
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if req.SubsysName == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no subsysName passed")
		klog.Error("no subsysName passed")
		return
	}
	sizeMB := req.SizeMB
	if sizeMB <= 0 {
		sizeMB = 16
	}
	subsysDir := fmt.Sprintf("/sys/kernel/config/nvmet/subsystems/%s", req.SubsysName)
	portDir := "/sys/kernel/config/nvmet/ports/" + nvmeLoopPortID
	backing := fmt.Sprintf("/tmp/nvme-loop-%s.img", req.SubsysName)

	attrScript := ""
	if req.Model != "" {
		attrScript += fmt.Sprintf("echo %q > %s/attr_model\n", req.Model, subsysDir)
	}
	if req.Serial != "" {
		attrScript += fmt.Sprintf("echo %q > %s/attr_serial\n", req.Serial, subsysDir)
	}

	cmd := fmt.Sprintf(`
set -e
modprobe nvmet nvme-loop
dd if=/dev/zero of=%s bs=1M count=%d
mkdir -p %s
echo 1 > %s/attr_allow_any_host
%s
mkdir -p %s/namespaces/1
echo -n %s > %s/namespaces/1/device_path
echo 1 > %s/namespaces/1/enable
if [ ! -d %s ]; then
  mkdir -p %s
  echo loop > %s/addr_trtype
fi
ln -sf %s %s/subsystems/%s
before=$(ls /dev/nvme*n1 2>/dev/null || true)
nvme connect -t loop -n %s -q hostnqn
sleep 1
after=$(ls /dev/nvme*n1 2>/dev/null || true)
newdev=$(comm -13 <(echo "$before" | sort) <(echo "$after" | sort))
udevadm settle 2>/dev/null || true
for link in /dev/disk/by-id/*; do
  [ -e "$link" ] || continue
  if [ "$(readlink -f "$link")" = "$(readlink -f "$newdev")" ]; then
    echo "$link"
    exit 0
  fi
done
echo "$newdev"
`, backing, sizeMB, subsysDir, subsysDir, attrScript, subsysDir, backing, subsysDir, subsysDir,
		portDir, portDir, portDir, subsysDir, portDir, req.SubsysName, req.SubsysName)
	bashitHost(cmd, w, r)
}

// NvmeLoopDelete tears down the target created by NvmeLoopCreate, then
// best-effort unloads nvme_loop/nvmet (left loaded if another virtual
// disk on the node still needs them).
func NvmeLoopDelete(w http.ResponseWriter, r *http.Request) {
	var req NvmeLoopDisk
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if req.SubsysName == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no subsysName passed")
		klog.Error("no subsysName passed")
		return
	}
	subsysDir := fmt.Sprintf("/sys/kernel/config/nvmet/subsystems/%s", req.SubsysName)
	portDir := "/sys/kernel/config/nvmet/ports/" + nvmeLoopPortID
	backing := fmt.Sprintf("/tmp/nvme-loop-%s.img", req.SubsysName)

	cmd := fmt.Sprintf(`
nvme disconnect -n %s 2>&1 || true
rm -f %s/subsystems/%s
rmdir %s 2>&1 || true
echo 0 > %s/namespaces/1/enable 2>&1 || true
rmdir %s/namespaces/1 2>&1 || true
rmdir %s 2>&1 || true
rm -f %s
modprobe -r nvme_loop nvmet 2>&1 || true
`, req.SubsysName, portDir, req.SubsysName, portDir, subsysDir, subsysDir, subsysDir, backing)
	bashitHost(cmd, w, r)
}

// VfioDiskRequest is the request body for /vfiobind, /vfiounbind and
// /resolvenvmepcidevice.
type VfioDiskRequest struct {
	PciAddress string `json:"pciAddress"`
}

// ResolveNvmePciDevice returns the "/dev/nvmeXnY" kernel block device for
// the NVMe controller at PciAddress, read-only (no binding/unbinding).
// Ground truth (nvme-cli/smartctl) must be captured against this path
// before VfioBind, since there is no kernel block device once the
// controller is vfio-pci-bound.
func ResolveNvmePciDevice(w http.ResponseWriter, r *http.Request) {
	var req VfioDiskRequest
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if req.PciAddress == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no pciAddress passed")
		klog.Error("no pciAddress passed")
		return
	}
	cmd := fmt.Sprintf(`
set -e
BDF="%s"
ctrl=$(basename /sys/bus/pci/devices/$BDF/nvme/nvme* 2>/dev/null)
ns=$(basename /sys/class/nvme/$ctrl/${ctrl}n* 2>/dev/null)
echo "/dev/$ns"
`, req.PciAddress)
	bashitHost(cmd, w, r)
}

// VfioBind unbinds the device at PciAddress (e.g. "0000:32:00.0") from
// whatever driver currently owns it and binds it to vfio-pci via
// driver_override, so only this one device is affected -- not every device
// sharing its vendor:device ID (e.g. an identical second NVMe drive), which
// the simpler `new_id` mechanism would also grab. Returns the "pcie://..."
// URI for DiskPool creation on success.
func VfioBind(w http.ResponseWriter, r *http.Request) {
	var req VfioDiskRequest
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if req.PciAddress == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no pciAddress passed")
		klog.Error("no pciAddress passed")
		return
	}
	cmd := fmt.Sprintf(`
set -e
BDF="%s"
modprobe vfio-pci
echo "vfio-pci" > /sys/bus/pci/devices/$BDF/driver_override
if [ -e /sys/bus/pci/devices/$BDF/driver ]; then
  echo "$BDF" > /sys/bus/pci/devices/$BDF/driver/unbind
fi
echo "$BDF" > /sys/bus/pci/drivers_probe
driver=$(basename "$(readlink -f /sys/bus/pci/devices/$BDF/driver)")
if [ "$driver" != "vfio-pci" ]; then
  echo "failed to bind $BDF to vfio-pci, bound to: $driver" >&2
  exit 1
fi
echo "pcie:///$BDF"
`, req.PciAddress)
	bashitHost(cmd, w, r)
}

// VfioUnbind reverses VfioBind: clears the driver_override on PciAddress and
// lets the kernel rebind it to its normal driver (e.g. nvme).
func VfioUnbind(w http.ResponseWriter, r *http.Request) {
	var req VfioDiskRequest
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&req); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if req.PciAddress == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no pciAddress passed")
		klog.Error("no pciAddress passed")
		return
	}
	cmd := fmt.Sprintf(`
set -e
BDF="%s"
echo "" > /sys/bus/pci/devices/$BDF/driver_override
if [ -e /sys/bus/pci/devices/$BDF/driver ]; then
  echo "$BDF" > /sys/bus/pci/devices/$BDF/driver/unbind
fi
echo "$BDF" > /sys/bus/pci/drivers_probe
driver=$(basename "$(readlink -f /sys/bus/pci/devices/$BDF/driver)" 2>/dev/null || echo none)
echo "$BDF unbound, now bound to: $driver"
`, req.PciAddress)
	bashitHost(cmd, w, r)
}

func NvmeConnectWithHostId(w http.ResponseWriter, r *http.Request) {
	var nvme Nvme
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&nvme); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	if nvme.TargetIp == "" || nvme.Nqn == "" || nvme.HostId == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no nvme target or nqn or host id passed")
		klog.Error("no nvme target or nqn or host id passed")
		return
	}

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = fmt.Sprintf("nvme connect -a %s -t tcp -s 8420 -n %s -q %s -I %s", nvme.TargetIp, nvme.Nqn, nvme.HostNqn, nvme.HostId)
	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func BlkDiscard(w http.ResponseWriter, r *http.Request) {
	var data blkDiscard
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&data); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
		return
	}
	if data.Device == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no device param passed")
		klog.Error("no device  param passed")
		return
	}

	cmdStr := "bash"
	params[0] = "-c"
	params[1] = fmt.Sprintf("blkdiscard %s %s", data.Device, data.Options)

	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		w.WriteHeader(InternalServerErrorCode)
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to execute command ", params[1], "Error", err)
		return
	}
	_, _ = fmt.Fprint(w, string(output))
	klog.Info(string(output))
}

func Cmp(w http.ResponseWriter, r *http.Request) {
	var paths CmpPaths
	params := make([]string, 2)

	d := json.NewDecoder(r.Body)
	if err := d.Decode(&paths); err != nil {
		_, _ = fmt.Fprint(w, err.Error())
		klog.Error("failed to read JSON encoded data, Error: ", err)
	}
	klog.Info("Running cmp on device, data: %v", paths)
	if paths.Path1 == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no path1 passed")
		klog.Error("no device path1 passed")
		return
	}
	if paths.Path2 == "" {
		w.WriteHeader(UnprocessableEntityErrorCode)
		_, _ = fmt.Fprint(w, "no path2 passed")
		klog.Error("no path2 passed")
		return
	}
	cmdStr := "bash"
	params[0] = "-c"
	params[1] = fmt.Sprintf("cmp -b %s %s", paths.Path1, paths.Path2)

	var errCode = ErrNone

	klog.Info("executing command ", params[1])
	cmd := exec.Command(cmdStr, params...)
	output, err := cmd.CombinedOutput()
	b64out := base64.StdEncoding.EncodeToString(output)
	if err != nil {
		errCode = ErrGeneral
		klog.Error("failed command ", params[1], " Error: ", err)
	}
	klog.Info(string(output))
	WrapResult(b64out, errCode, w)
}

// EnableNetworkInterface enable network interface
func EnableNetworkInterface(w http.ResponseWriter, r *http.Request) {
	var msg string
	var iface NetworkInterface
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&iface); err != nil {
		msg = fmt.Sprintf("failed to read JSON encoded data, Error: %s", err.Error())
		klog.Error(msg)
		WrapResult(msg, ErrJsonDecode, w)
		return
	}

	if iface.NetworkInterface == "" {
		msg = "no network interface name passed"
		klog.Error(msg)
		WrapResult(msg, UnprocessableEntityErrorCode, w)
		return
	}
	klog.Info("enable network interface, data: %v", iface)

	iFaceUpCommand := fmt.Sprintf("ifconfig %s up", iface.NetworkInterface)
	output, err := bashLocal(iFaceUpCommand)
	if err != nil {
		msg = fmt.Sprintf("cannot enable network interface, Error %s", err.Error())
		klog.Error(msg)
		WrapResult(msg, ErrExecFailed, w)
		return
	}
	WrapResult(string(output), ErrNone, w)
}

// DisableNetworkInterface disable network interface
func DisableNetworkInterface(w http.ResponseWriter, r *http.Request) {
	var msg string
	var iface NetworkInterface
	d := json.NewDecoder(r.Body)
	if err := d.Decode(&iface); err != nil {
		msg = fmt.Sprintf("failed to read JSON encoded data, Error: %s", err.Error())
		klog.Error(msg)
		WrapResult(msg, ErrJsonDecode, w)
		return
	}
	if iface.NetworkInterface == "" {
		msg = "no interface name passed"
		klog.Error(msg)
		WrapResult(msg, UnprocessableEntityErrorCode, w)
		return
	}
	klog.Info("disable network interface, data: %v", iface)

	iFaceDownCommand := fmt.Sprintf("ifconfig %s down", iface.NetworkInterface)
	output, err := bashLocal(iFaceDownCommand)
	if err != nil {
		msg = fmt.Sprintf("cannot disable network interface, Error %s", err.Error())
		klog.Error(msg)
		WrapResult(msg, ErrExecFailed, w)
		return
	}
	WrapResult(string(output), ErrNone, w)
}

func resolveBlockDevice(dev string) (string, error) {
	resolved, err := filepath.EvalSymlinks(dev)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

type DmCreateResponse struct {
	Device string `json:"device"`
}

func createPassThroughDevice(w http.ResponseWriter, r *http.Request) {
	var req DmDevice

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	backing, err := resolveBlockDevice(req.Device)
	if err != nil {
		klog.Error("resolve failed:", err)
		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	name := filepath.Base(backing) + "-timeout"
	table := fmt.Sprintf("0 %d linear %s 0", req.Sectors, backing)

	klog.Infof("Creating passthrough device: %s", name)

	cmd := exec.Command("dmsetup", "--noudevsync", "create", name, "--table", table)
	out, err := cmd.CombinedOutput()
	if err != nil {
		klog.Error("dmsetup create failed:", string(out))
		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	klog.Infof("Created passthrough device: %s", name)

	resp := DmCreateResponse{
		Device: name,
	}

	respBytes, err := json.Marshal(resp)
	if err != nil {
		klog.Error("json marshal failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	WrapResult(string(respBytes), ErrNone, w)
}

func suspendDevice(w http.ResponseWriter, r *http.Request) {

	var req DmDevice

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}
	name := filepath.Base(req.Device)

	klog.Infof("Suspending device: %s", name)

	cmd := exec.Command(
		"chroot", "/host",
		"dmsetup", "suspend",
		name,
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		klog.Error("dmsetup suspend failed:", string(out))
		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	klog.Infof("Suspended device: %s", name)
	WrapResult("suspended "+name, ErrNone, w)
}

func isDeviceActive(name string) bool {
	out, err := exec.Command(
		"chroot", "/host",
		"dmsetup", "info",
		"-c",
		"--noheadings",
		"-o", "name,attr",
		name,
	).CombinedOutput()

	if err != nil {
		return false
	}

	line := strings.TrimSpace(string(out))
	if line == "" {
		return false
	}

	// Extract attr (works for both "name:attr" and "name attr")
	attr := ""
	if i := strings.Index(line, ":"); i != -1 {
		attr = line[i+1:]
	} else {
		parts := strings.Fields(line)
		if len(parts) > 1 {
			attr = parts[1]
		}
	}

	// active if no 's'
	return attr != "" && !strings.Contains(attr, "s")
}

func resumeDevice(w http.ResponseWriter, r *http.Request) {
	var req DmDevice

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	name := filepath.Base(req.Device)
	klog.Infof("Resuming device (noflush): %s", name)

	// Timeout to prevent hanging forever
	ctx, cancel := context.WithTimeout(context.Background(), dmsetupTimeout)
	defer cancel()

	start := time.Now()

	cmd := exec.CommandContext(
		ctx,
		"chroot", "/host",
		"dmsetup", "resume",
		"--noflush",
		name,
	)

	out, err := cmd.CombinedOutput()
	duration := time.Since(start)

	// Handle timeout and verify actual device state
	if ctx.Err() == context.DeadlineExceeded {

		if isDeviceActive(name) {
			klog.Infof("Device %s is active ", name)
			WrapResult("resumed "+name+"", ErrNone, w)
			return
		}

		klog.Errorf("dmsetup resume timed out and device still suspended: %s", string(out))
		WrapResult("dmsetup resume timeout", ErrExecFailed, w)
		return
	}

	// Handle execution error → still verify state
	if err != nil {
		klog.Warningf("dmsetup resume returned error for %s: %s, verifying state...", name, string(out))

		if isDeviceActive(name) {
			klog.Infof("Device %s is active despite error", name)
			WrapResult("resumed "+name+"", ErrNone, w)
			return
		}

		klog.Errorf("dmsetup resume failed for %s: %s", name, string(out))
		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	klog.Infof("Resumed device: %s (took %v)", name, duration)
	WrapResult("resumed "+name, ErrNone, w)
}

func removeDevice(w http.ResponseWriter, r *http.Request) {
	var req DmDevice

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	name := filepath.Base(req.Device)
	klog.Infof("Removing passthrough device: %s", name)

	// Use timeout to avoid blocking
	ctx, cancel := context.WithTimeout(context.Background(), dmsetupTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "dmsetup", "remove", "--deferred", name)
	err := cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		klog.Warningf("dmsetup remove timed out for %s", name)
		WrapResult("remove triggered "+name+" (timeout)", ErrNone, w)
		return
	}

	if err != nil {
		klog.Warningf("dmsetup remove error for %s: %v", name, err)
		WrapResult("remove attempted "+name, ErrNone, w)
		return
	}

	klog.Infof("Removed passthrough device: %s", name)
	WrapResult("removed "+name, ErrNone, w)
}

func getDeviceSizeInSectors(w http.ResponseWriter, r *http.Request) {
	var req DmDevice

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	backing, err := resolveBlockDevice(req.Device)
	if err != nil {
		klog.Error("resolve failed:", err)
		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	cmd := exec.Command("blockdev", "--getsz", backing)

	out, err := cmd.CombinedOutput()
	if err != nil {
		klog.Error("blockdev failed:", string(out))
		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	size := strings.TrimSpace(string(out))

	klog.Infof("Device %s size(sectors): %s", backing, size)
	WrapResult(size, ErrNone, w)
}

func dmSuspend(dmName string) error {
	cmd := exec.Command("chroot", "/host", "dmsetup", "--noudevsync", "suspend", dmName)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("suspend failed: %s", string(out))
	}
	return nil
}

func dmResume(dmName string) error {
	cmd := exec.Command("chroot", "/host", "dmsetup", "--noudevsync", "resume", dmName)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("resume failed: %s", string(out))
	}
	return nil
}

func dmReload(dmName, table string) error {
	cmd := exec.Command("chroot", "/host", "dmsetup", "--noudevsync", "reload", dmName, "--table", table)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("reload failed: %s", string(out))
	}
	return nil
}

func reloadDevice(w http.ResponseWriter, r *http.Request) {
	var device Device

	// Decode request
	if err := json.NewDecoder(r.Body).Decode(&device); err != nil {
		klog.Error("decode failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	dmName := filepath.Base(device.Device)
	table := strings.TrimSpace(device.Table)

	klog.Infof("Reloading device: %s with table: %s", dmName, table)

	cmd := exec.Command("chroot", "/host", "dmsetup", "info", dmName)
	if out, err := cmd.CombinedOutput(); err != nil {
		klog.Error("dmsetup info failed:", string(out))
		WrapResult(string(out), ErrExecFailed, w)
		return
	}

	if err := dmSuspend(dmName); err != nil {
		klog.Error(err, "suspend failed", "device", dmName)
		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	if err := dmReload(dmName, table); err != nil {
		klog.Error(err, "reload failed", "device", dmName)

		if resumeErr := dmResume(dmName); resumeErr != nil {
			klog.Error(resumeErr, "resume failed after reload failure", "device", dmName)
		}

		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	if err := dmResume(dmName); err != nil {
		klog.Error(err, "resume failed", "device", dmName)
		WrapResult(err.Error(), ErrExecFailed, w)
		return
	}

	klog.Infof("Reloaded device successfully: %s", dmName)

	resp := DmCreateResponse{
		Device: device.Device,
	}

	respBytes, err := json.Marshal(resp)
	if err != nil {
		klog.Error("json marshal failed:", err)
		WrapResult(err.Error(), ErrJsonDecode, w)
		return
	}

	WrapResult(string(respBytes), ErrNone, w)
}
