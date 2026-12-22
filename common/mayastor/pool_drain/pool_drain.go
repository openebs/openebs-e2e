package pool_drain

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/openebs/openebs-e2e/common"
	"github.com/openebs/openebs-e2e/common/controlplane"
	v1 "github.com/openebs/openebs-e2e/common/controlplane/v1"
	"github.com/openebs/openebs-e2e/common/custom_resources"
	e2eagent "github.com/openebs/openebs-e2e/common/e2e_agent"
	"github.com/openebs/openebs-e2e/common/e2e_config"
	"github.com/openebs/openebs-e2e/common/k8stest"
	"github.com/openebs/openebs-e2e/common/platform"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// Phase name constants for a pool drain (PoolDrainPhase in the REST schema).
const (
	PhaseQueued           = "Queued"
	PhaseDraining         = "Draining"
	PhaseAwaitingCleanup  = "AwaitingCleanup"
	PhasePartiallyDrained = "PartiallyDrained"
	PhaseDrained          = "Drained"
	PhaseCancelled        = "Cancelled"
)

// Phase-reason constants: why a pool's drain sits in its current phase
// (PoolDrainPhaseReason in the REST schema).
const (
	PhaseReasonWaitingForSlot       = "WaitingForSlot"
	PhaseReasonOfflinePool          = "OfflinePool"
	PhaseReasonSingleReplicaEvction = "SingleReplicaEviction"
	PhaseReasonImportCordoned       = "ImportCordoned"
	PhaseReasonSnapshotsRetained    = "SnapshotsRetained"
)

// FioLoops is high enough for fio to keep running, and the volume published, through a drain.
const FioLoops = 1000

// Snapshot-policy constants (PoolDrainSnapshotPolicy in the REST schema).
const (
	SnapshotPolicyIgnore     = "Ignore"
	SnapshotPolicyAcceptLoss = "AcceptLoss"
)

// FixMe : error messages below are drafted from the design docs/BDD, not yet
// observed live - update with the real plugin output once it ships.
var (
	// DestroyPoolWithoutDrain: deleting a pool that still has replica/snapshot
	// allocation on it (drain not yet run, or not run to completion).
	DestroyPoolWithoutDrain = "please drain the diskpool before attempting destroy"
	// DrainPoolConflictingSnapshotFlags: --snapshot-policy passed twice with
	// conflicting values (real plugin wording).
	DrainPoolConflictingSnapshotFlags = "cannot be used multiple times"
)

// VerifyPoolDrainPhase verifies a pool's drain has reached the given phase.
func VerifyPoolDrainPhase(poolID string, expectedPhase string) (bool, error) {
	logf.Log.Info("Verifying pool drain phase", "pool", poolID, "expected", expectedPhase)

	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}

	logf.Log.Info("Pool drain progress", "pool", poolID, "phase", progress.Phase)
	return progress.Phase == expectedPhase, nil
}

// VerifyPoolDrainInitialSet verifies a drain record's Initial usage snapshot has
// been populated (non-nil) - absent while the drain is still Queued.
func VerifyPoolDrainInitialSet(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	return progress.Initial != nil, nil
}

// VerifyPoolDrainPhaseReason verifies a pool's drain phase reason, e.g.
// distinguishing why a pool landed at PartiallyDrained (SnapshotsRetained vs
// SingleReplicaEviction vs ImportCordoned).
func VerifyPoolDrainPhaseReason(poolID string, expectedReason string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	return progress.Reason != nil && *progress.Reason == expectedReason, nil
}

// VerifyPoolDrained verifies a pool has fully drained: phase Drained with zero
// live replicas, zero used allocation, and zero committed allocation remaining.
// The drain record itself never carries a "current" usage snapshot - only
// Initial - so current usage is read live off the pool.
func VerifyPoolDrained(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	if progress.Phase != PhaseDrained {
		logf.Log.Info("Pool not yet Drained", "pool", poolID, "phase", progress.Phase)
		return false, nil
	}
	current, err := controlplane.GetPoolLiveUsage(poolID)
	if err != nil {
		return false, err
	}
	committedZero := current.Committed == nil || *current.Committed == 0
	return current.ReplicaCount == 0 && current.Used == 0 && committedZero, nil
}

// VerifyPoolPartiallyDrained verifies a pool reached PartiallyDrained. Call
// VerifyPoolDrainPhaseReason to distinguish SnapshotsRetained, SingleReplicaEviction, or ImportCordoned.
func VerifyPoolPartiallyDrained(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	if progress.Phase != PhasePartiallyDrained {
		logf.Log.Info("Pool not PartiallyDrained", "pool", poolID, "phase", progress.Phase)
		return false, nil
	}
	return true, nil
}

// GetMovingReplicas returns the ids of replicas currently being moved off a draining pool.
func GetMovingReplicas(poolID string) ([]string, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(progress.MovingReplicas))
	for _, move := range progress.MovingReplicas {
		if move.MovingReplica != nil {
			ids = append(ids, *move.MovingReplica)
		}
	}
	return ids, nil
}

// GetVolumeReplicaMove returns the in-flight move of a volume found in the drain state of any pool, or nil.
func GetVolumeReplicaMove(volUuid string) (*v1.PoolReplicaMove, error) {
	pools, err := controlplane.ListMsPools()
	if err != nil {
		return nil, err
	}
	for _, pool := range pools {
		progress, err := controlplane.GetPoolDrainProgressOrNil(pool.Name)
		if err != nil {
			return nil, err
		}
		if progress == nil {
			continue
		}
		for ix := range progress.MovingReplicas {
			if progress.MovingReplicas[ix].Volume == volUuid {
				return &progress.MovingReplicas[ix], nil
			}
		}
	}
	return nil, nil
}

// VerifyPoolInitialAndCurrentReplicaCountZero verifies a drain record's Initial
// replica count is 0, and the pool's current (live) replica count is also 0.
func VerifyPoolInitialAndCurrentReplicaCountZero(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	if progress.Initial == nil {
		return false, nil
	}
	current, err := controlplane.GetPoolLiveUsage(poolID)
	if err != nil {
		return false, err
	}
	return progress.Initial.ReplicaCount == 0 && current.ReplicaCount == 0, nil
}

// VerifyPoolSnapshotCount verifies the pool's current (live) snapshot count
// matches the expected value.
func VerifyPoolSnapshotCount(poolID string, expected uint64) (bool, error) {
	current, err := controlplane.GetPoolLiveUsage(poolID)
	if err != nil {
		return false, err
	}
	return current.SnapshotCount == expected, nil
}

// VerifyPoolInitialAndCurrentSnapshotCountsMatch verifies a drain record's
// Initial snapshot count equals the pool's current (live) snapshot count -
// used by scenarios where snapshots are retained (--ignore-snapshots), so the
// count shouldn't have moved since the drain started.
func VerifyPoolInitialAndCurrentSnapshotCountsMatch(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	if progress.Initial == nil {
		return false, nil
	}
	current, err := controlplane.GetPoolLiveUsage(poolID)
	if err != nil {
		return false, err
	}
	return progress.Initial.SnapshotCount == current.SnapshotCount, nil
}

// VerifyPoolReplicaCountZero verifies the pool's current (live) replica count is zero.
func VerifyPoolReplicaCountZero(poolID string) (bool, error) {
	current, err := controlplane.GetPoolLiveUsage(poolID)
	if err != nil {
		return false, err
	}
	return current.ReplicaCount == 0, nil
}

// VerifyPoolDrainRecordCleared verifies a pool has no drain record - the state
// after aborting/uncordoning a drain, or a pool that has never been drained.
func VerifyPoolDrainRecordCleared(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgressOrNil(poolID)
	if err != nil {
		return false, err
	}
	return progress == nil, nil
}

// VerifyPoolDrainSpecCleared verifies a pool has no drain spec - the state after uncordon --drain.
func VerifyPoolDrainSpecCleared(poolID string) (bool, error) {
	spec, err := controlplane.GetPoolDrainSpecOrNil(poolID)
	if err != nil {
		return false, err
	}
	return spec == nil, nil
}

// VerifyPoolDrainSnapshotPolicy verifies a pool's requested snapshot policy.
func VerifyPoolDrainSnapshotPolicy(poolID string, expected string) (bool, error) {
	spec, err := controlplane.GetPoolDrainSpec(poolID)
	if err != nil {
		return false, err
	}
	return spec.Policy.SnapshotPolicy == expected, nil
}

// ListPoolsInDrainPhase returns the names of every pool in the cluster currently in the given drain phase.
func ListPoolsInDrainPhase(phase string) ([]string, error) {
	pools, err := controlplane.ListMsPools()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, pool := range pools {
		progress, err := controlplane.GetPoolDrainProgressOrNil(pool.Name)
		if err != nil {
			return nil, err
		}
		if progress != nil && progress.Phase == phase {
			names = append(names, pool.Name)
		}
	}
	return names, nil
}

// VerifyPoolDrainCurrentEmpty verifies a pool's drain record reports no current usage, as for an Offline pool.
func VerifyPoolDrainCurrentEmpty(poolID string) (bool, error) {
	progress, err := controlplane.GetPoolDrainProgress(poolID)
	if err != nil {
		return false, err
	}
	return progress.Current == nil, nil
}

// VerifyPoolStatus verifies the DiskPool status of a pool, e.g. Online or Offline.
func VerifyPoolStatus(poolID string, expected string) (bool, error) {
	pool, err := custom_resources.GetMsPool(poolID)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(pool.GetPoolStatusWithFallback(), expected), nil
}

// ListOtherPoolsInDrainPhase returns the pools of the given set, other than excluded, that are in the given drain phase.
func ListOtherPoolsInDrainPhase(pools []string, excluded string, phase string) ([]string, error) {
	var others []string
	for _, pool := range pools {
		if pool == excluded {
			continue
		}
		current, err := controlplane.GetPoolDrainPhase(pool)
		if err != nil {
			return nil, err
		}
		if current == phase {
			others = append(others, pool)
		}
	}
	return others, nil
}

// VerifyPoolCordonedExceptImport verifies a pool is cordoned for everything except import.
func VerifyPoolCordonedExceptImport(poolID string) (bool, error) {
	status, err := controlplane.GetPoolCordonStatus(poolID)
	if err != nil {
		return false, err
	}
	if !status.IsCordoned {
		return false, nil
	}
	hasConstraint := func(name string) bool {
		for _, c := range status.Constraints {
			if c == name {
				return true
			}
		}
		return false
	}
	return hasConstraint("replicas") && hasConstraint("snapshots") && hasConstraint("restores") &&
		!hasConstraint("import"), nil
}

// VerifyVolumeReplicaMovePopulated verifies a volume's replica_move marker is populated.
func VerifyVolumeReplicaMovePopulated(volUuid string) (bool, error) {
	move, err := GetVolumeReplicaMove(volUuid)
	if err != nil {
		return false, err
	}
	return move != nil, nil
}

// VerifyVolumeMovingReplica verifies a volume's replica_move marker names the given moving replica.
func VerifyVolumeMovingReplica(volUuid string, replicaId string) (bool, error) {
	move, err := GetVolumeReplicaMove(volUuid)
	if err != nil {
		return false, err
	}
	return move != nil && move.MovingReplica != nil && *move.MovingReplica == replicaId, nil
}

// VerifyVolumeSpareReplicaPopulated verifies a volume's replica_move marker has a placed spare_replica.
func VerifyVolumeSpareReplicaPopulated(volUuid string) (bool, error) {
	move, err := GetVolumeReplicaMove(volUuid)
	if err != nil {
		return false, err
	}
	return move != nil && move.SpareReplica != nil, nil
}

// VerifyVolumeReplicaMoveNeedSpare verifies whether a move wants a spare - derived from SpareReplica's presence.
func VerifyVolumeReplicaMoveNeedSpare(volUuid string, expected bool) (bool, error) {
	move, err := GetVolumeReplicaMove(volUuid)
	if err != nil {
		return false, err
	}
	return move != nil && (move.SpareReplica != nil) == expected, nil
}

// VerifyVolumeReplicaMoveApplied verifies a move's placement_started_at is set (BDD's "applied_at").
func VerifyVolumeReplicaMoveApplied(volUuid string) (bool, error) {
	move, err := GetVolumeReplicaMove(volUuid)
	if err != nil {
		return false, err
	}
	return move != nil && move.PlacementStartedAt != nil, nil
}

// VerifyVolumeReplicaMoveUnwind verifies a move's unwind reason (UnwindCancelled/UnwindRespare).
func VerifyVolumeReplicaMoveUnwind(volUuid string, expected string) (bool, error) {
	move, err := GetVolumeReplicaMove(volUuid)
	if err != nil {
		return false, err
	}
	return move != nil && move.UnwindSpare != nil && *move.UnwindSpare == expected, nil
}

// AbortAllPoolDrains is an AfterEach-style cleanup utility: aborts any drain still
// queued or in progress on every pool in the cluster.
func AbortAllPoolDrains() error {
	pools, err := controlplane.ListMsPools()
	if err != nil {
		return err
	}

	var lastErr error
	for _, pool := range pools {
		phase, err := controlplane.GetPoolDrainPhase(pool.Name)
		if err != nil {
			lastErr = err
			continue
		}
		// AwaitingCleanup is already unwinding to Drained on its own - nothing left to abort.
		if phase == "" || phase == PhaseCancelled || phase == PhaseAwaitingCleanup {
			continue
		}
		logf.Log.Info("pool still draining, aborting", "pool", pool.Name, "phase", phase)
		if err := controlplane.AbortPoolDrain(pool.Name); err != nil {
			lastErr = fmt.Errorf("AbortPoolDrain(%s) failed: %v", pool.Name, err)
		}
	}
	return lastErr
}

// DeployVolumeAndGetTopology deploys a 3-replica volume and returns its app, uuid, and replica topology.
func DeployVolumeAndGetTopology(decor string) (*k8stest.FioApp, string, common.ReplicaTopology, error) {
	fio := &k8stest.FioApp{
		Decor:        decor,
		VolSizeMb:    200,
		VolType:      common.VolFileSystem,
		ReplicaCount: 3,
		Loops:        FioLoops,
	}
	if err := fio.DeployApp(); err != nil {
		return nil, "", nil, fmt.Errorf("failed to create volume and fio app, error: %v", err)
	}

	volUuid := fio.GetVolUuid()
	if volUuid == "" {
		return nil, "", nil, fmt.Errorf("volume UUID must not be empty")
	}

	topology, err := k8stest.GetMsvReplicaTopology(volUuid)
	if err != nil {
		return nil, "", nil, fmt.Errorf("failed to get replica topology for volume %s, error: %v", volUuid, err)
	}
	if len(topology) != 3 {
		return nil, "", nil, fmt.Errorf("volume %s should have 3 replicas, got %d", volUuid, len(topology))
	}

	return fio, volUuid, topology, nil
}

// CommonPoolWithReplicasOfBothVolumes deploys two 3-replica volumes and returns their shared pool.
func CommonPoolWithReplicasOfBothVolumes(decor1, decor2 string) (poolName string, replicaIds []string, apps []*k8stest.FioApp, err error) {
	fio1, _, topology1, err := DeployVolumeAndGetTopology(decor1)
	if err != nil {
		return "", nil, nil, err
	}
	fio2, _, topology2, err := DeployVolumeAndGetTopology(decor2)
	if err != nil {
		return "", nil, []*k8stest.FioApp{fio1}, err
	}
	apps = []*k8stest.FioApp{fio1, fio2}

	poolToReplica1 := make(map[string]string)
	for replicaId, replica := range topology1 {
		poolToReplica1[replica.Pool] = replicaId
	}
	poolToReplica2 := make(map[string]string)
	for replicaId, replica := range topology2 {
		poolToReplica2[replica.Pool] = replicaId
	}

	for pool, replica1 := range poolToReplica1 {
		if replica2, ok := poolToReplica2[pool]; ok {
			return pool, []string{replica1, replica2}, apps, nil
		}
	}
	return "", nil, apps, fmt.Errorf("expected a pool hosting a replica of both 3-replica volumes")
}

// AttachedDiskPool is a pool created on a newly attached cloud volume, with the volume name needed to remove it.
type AttachedDiskPool struct {
	Name    string
	Node    string
	VolName string
}

// CreateAttachedDiskPools attaches extraPerNode new volumes to every given node and creates a pool on each.
func CreateAttachedDiskPools(nodes []string, extraPerNode int, sizeGB int) ([]AttachedDiskPool, error) {
	var created []AttachedDiskPool
	platformIfc := platform.Create()
	for _, node := range nodes {
		for ix := 0; ix < extraPerNode; ix++ {
			volName := fmt.Sprintf("pool-drain-extra-%d-%s", ix+1, node)
			// record before creating so a failed create still gets its volume removed
			pool := AttachedDiskPool{Name: fmt.Sprintf("extra-pool-%d-on-%s", ix+1, node), Node: node, VolName: volName}
			created = append(created, pool)
			devicePath, err := platformIfc.CreateVolume(volName, sizeGB, node)
			if err != nil {
				return created, err
			}
			if _, err = custom_resources.CreateMsPool(pool.Name, node, []string{devicePath}); err != nil {
				return created, fmt.Errorf("failed to create pool %s on %s: %v", pool.Name, devicePath, err)
			}
		}
	}
	return created, nil
}

// DeleteAttachedDiskPools deletes the pools and the attached volumes, ignoring ones that were never created.
func DeleteAttachedDiskPools(pools []AttachedDiskPool) error {
	var lastErr error
	platformIfc := platform.Create()
	for _, pool := range pools {
		if err := custom_resources.DeleteMsPool(pool.Name); err != nil && !strings.Contains(strings.ToLower(err.Error()), "not found") {
			logf.Log.Info("failed to delete pool", "pool", pool.Name, "error", err.Error())
			lastErr = err
		}
		if err := platformIfc.DeleteVolume(pool.VolName); err != nil && !strings.Contains(strings.ToLower(err.Error()), "not found") {
			lastErr = err
		}
	}
	return lastErr
}

// DelayedDiskPool is a pool created on a newly attached cloud volume that sits behind a dm-delay device.
type DelayedDiskPool struct {
	AttachedDiskPool
	NodeIp string
	Device string
}

// CreateDelayedDiskPool attaches a new volume to the node, puts a dm-delay device of delayMs on it and creates a pool on that device.
func CreateDelayedDiskPool(node string, sizeGB int, delayMs int) (DelayedDiskPool, error) {
	volName := fmt.Sprintf("pool-drain-extra-delay-%s", node)
	// record before creating so a failed create still gets its volume removed
	pool := DelayedDiskPool{AttachedDiskPool: AttachedDiskPool{Name: fmt.Sprintf("delay-pool-on-%s", node), Node: node, VolName: volName}}
	devicePath, err := platform.Create().CreateVolume(volName, sizeGB, node)
	if err != nil {
		return pool, err
	}
	nodeIp, err := k8stest.GetNodeIPAddress(node)
	if err != nil {
		return pool, err
	}
	pool.NodeIp = *nodeIp
	pool.Device = devicePath
	sectors, err := e2eagent.GetDeviceSizeInSectors(pool.NodeIp, devicePath)
	if err != nil {
		return pool, fmt.Errorf("failed to get size of %s: %v", devicePath, err)
	}
	table := fmt.Sprintf("0 %d delay %s 0 %d", sectors, devicePath, delayMs)
	delayDevice, err := e2eagent.CreateFaultyDevice(pool.NodeIp, devicePath, table)
	if err != nil {
		return pool, fmt.Errorf("failed to create dm-delay device on %s: %v", devicePath, err)
	}
	if _, err = custom_resources.CreateMsPool(pool.Name, node, []string{strings.TrimSpace(delayDevice)}); err != nil {
		return pool, fmt.Errorf("failed to create pool %s on %s: %v", pool.Name, delayDevice, err)
	}
	return pool, nil
}

// WaitForPoolDeleted waits until the control plane no longer reports the pool.
// It returns an error instead of failing the test, so that it can be used in the middle of a cleanup.
func WaitForPoolDeleted(poolName string, timeoutSecs int) error {
	var lastErr error
	for start := time.Now(); ; time.Sleep(5 * time.Second) {
		msp, err := controlplane.GetMsPool(poolName)
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil
		}
		if err == nil && msp == nil {
			return nil
		}
		lastErr = err
		if time.Since(start) >= time.Duration(timeoutSecs)*time.Second {
			return fmt.Errorf("pool %s was not deleted within %d seconds, last error: %v", poolName, timeoutSecs, lastErr)
		}
	}
}

// DeleteDelayedDiskPool deletes the pool, its dm-delay device and the attached volume, ignoring ones that were never created.
func DeleteDelayedDiskPool(pool DelayedDiskPool) error {
	var lastErr error
	if err := custom_resources.DeleteMsPool(pool.Name); err != nil && !strings.Contains(strings.ToLower(err.Error()), "not found") {
		lastErr = err
	}
	if pool.NodeIp != "" && pool.Device != "" {
		if _, err := e2eagent.DeleteFaultyDevice(pool.NodeIp, pool.Device); err != nil {
			logf.Log.Info("failed to delete dm-delay device", "device", pool.Device, "error", err.Error())
			lastErr = err
		}
	}
	if err := platform.Create().DeleteVolume(pool.VolName); err != nil && !strings.Contains(strings.ToLower(err.Error()), "not found") {
		lastErr = err
	}
	return lastErr
}

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*m")

// GetCoreAgentLogLines returns the core agent log lines since the given time, with ANSI colour codes stripped.
func GetCoreAgentLogLines(since time.Time) ([]string, error) {
	config := e2e_config.GetConfig().Product
	cmd := exec.Command("kubectl", "-n", common.NSMayastor(), "logs", "deploy/"+config.ControlPlaneCoreAgent,
		"-c", config.AgentCoreContainerName, "--tail=-1", "--since-time="+since.UTC().Format(time.RFC3339))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("failed to get core agent logs: %v, output: %s", err, out)
	}
	return strings.Split(ansiEscape.ReplaceAllString(string(out), ""), "\n"), nil
}
