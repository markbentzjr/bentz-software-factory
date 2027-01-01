package loop

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/dispatcher"
	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/internal/orderx"
	"github.com/poteto/noodle/internal/reducer"
	"github.com/poteto/noodle/internal/state"
	"github.com/poteto/noodle/internal/statusfile"
	"github.com/poteto/noodle/internal/taskreg"
	"github.com/poteto/noodle/mise"
	"github.com/poteto/noodle/monitor"
	loopruntime "github.com/poteto/noodle/runtime"
	"github.com/poteto/noodle/worktree"
)

type State string

const (
	StateRunning  State = "running"
	StatePaused   State = "paused"
	StateDraining State = "draining"
	StateIdle     State = "idle"
)

// Type aliases — orderx is canonical.
type Stage = orderx.Stage
type Order = orderx.Order
type OrdersFile = orderx.OrdersFile

// Re-export orderx status constants for in-package use.
const (
	StageStatusPending   = orderx.StageStatusPending
	StageStatusActive    = orderx.StageStatusActive
	StageStatusMerging   = orderx.StageStatusMerging
	StageStatusCompleted = orderx.StageStatusCompleted
	StageStatusFailed    = orderx.StageStatusFailed
	StageStatusCancelled = orderx.StageStatusCancelled
)

const (
	OrderStatusActive    = orderx.OrderStatusActive
	OrderStatusCompleted = orderx.OrderStatusCompleted
	OrderStatusFailed    = orderx.OrderStatusFailed
)

type StageResultStatus string

const (
	StageResultCompleted StageResultStatus = "completed"
	StageResultFailed    StageResultStatus = "failed"
	StageResultCancelled StageResultStatus = "cancelled"
)

type ControlCommand struct {
	ID       string    `json:"id"`
	Action   string    `json:"action"`
	OrderID  string    `json:"order_id,omitempty"`
	Name     string    `json:"name,omitempty"`
	Target   string    `json:"target,omitempty"`
	Prompt   string    `json:"prompt,omitempty"`
	Value    string    `json:"value,omitempty"`
	TaskKey  string    `json:"task_key,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Model    string    `json:"model,omitempty"`
	Role     string    `json:"role,omitempty"`
	Skill    string    `json:"skill,omitempty"`
	At       time.Time `json:"at,omitempty"`
}

type ControlAck struct {
	ID      string             `json:"id"`
	Action  string             `json:"action"`
	Status  string             `json:"status"`
	Message string             `json:"message,omitempty"`
	Failure *ControlAckFailure `json:"failure,omitempty"`
	At      time.Time          `json:"at"`
}

type StageResult struct {
	OrderID      string
	StageIndex   int
	Attempt      int
	Status       StageResultStatus
	SessionID    string
	Generation   uint64
	IsSchedule   bool
	IsBootstrap  bool
	WorktreeName string
	WorktreePath string
	Error        error
	CompletedAt  time.Time
}

// cookIdentity holds the fields shared across all cook handle types.
type cookIdentity struct {
	orderID    string
	stageIndex int
	stage      Stage
	plan       []string
}

type cookHandle struct {
	cookIdentity
	orderStatus       orderx.OrderStatus
	session           loopruntime.SessionHandle
	sessionID         string
	worktreeName      string
	worktreePath      string
	attempt           int
	generation        uint64
	startedAt         time.Time
	displayName       string // stable kitchen name, preserved across retries
	dispatchedRuntime string // actual runtime used (may differ from stage.Runtime after fallback)
	deliveryMode      string // delivery identity captured when a session is adopted
	deliveryBranch    string
	deliveryHead      string
	failureKind       string
	preservation      *worktreePreservation
	mergeMode         string
	mergeBranch       string
	mergeHead         string
}

// worktreePreservation is durable recovery state for cook work that must not
// be discarded after a failed merge or cancellation.
type worktreePreservation struct {
	OrderID        string    `json:"order_id"`
	StageIndex     int       `json:"stage_index"`
	SessionID      string    `json:"session_id,omitempty"`
	WorktreeName   string    `json:"worktree_name"`
	WorktreePath   string    `json:"worktree_path"`
	Branch         string    `json:"branch"`
	Head           string    `json:"head"`
	WorktreeHead   string    `json:"worktree_head,omitempty"`
	RemoteBranch   string    `json:"remote_branch,omitempty"`
	RemoteHead     string    `json:"remote_head,omitempty"`
	Mode           string    `json:"mode"`
	FailureKind    string    `json:"failure_kind"`
	Dirty          bool      `json:"dirty"`
	UntrackedFiles int       `json:"untracked_files,omitempty"`
	CheckpointPath string    `json:"checkpoint_path,omitempty"`
	MetadataError  string    `json:"metadata_error,omitempty"`
	PreservedAt    time.Time `json:"preserved_at"`
}

// pendingReviewCook is a completed cook waiting for human merge/reject.
type pendingReviewCook struct {
	cookIdentity
	worktreeName string
	worktreePath string
	sessionID    string
	reason       string
}

type WorktreeManager interface {
	Create(name string, opts ...worktree.CreateOpts) error
	Merge(name string, opts ...worktree.MergeOpts) error
	MergeRemoteBranch(branch string, opts ...worktree.MergeRemoteOpts) error
	Cleanup(name string, opts ...worktree.CleanupOpts) error
	HasUnmergedCommits(name string) (bool, error)
	Inspect(name string) (worktree.WorktreeState, error)
}

type AdapterRunner interface {
	Run(ctx context.Context, adapterName, action string, options adapter.RunOptions) (string, error)
}

type MiseBuilder interface {
	Build(ctx context.Context, activeSummary mise.ActiveSummary, recentHistory []mise.HistoryItem) (mise.Brief, []string, bool, error)
}

type Monitor interface {
	RunOnce(ctx context.Context) ([]monitor.SessionMeta, error)
}

type Dependencies struct {
	Runtimes       map[string]loopruntime.Runtime
	Worktree       WorktreeManager
	Adapter        AdapterRunner
	Mise           MiseBuilder
	Monitor        Monitor
	Registry       taskreg.Registry
	EventSink      dispatcher.SessionEventSink
	Logger         *slog.Logger
	Now            func() time.Time
	OrdersFile     string
	OrdersNextFile string
	StatusFile     string
}

type Loop struct {
	projectDir  string
	runtimeDir  string
	config      config.Config
	registry    taskreg.Registry
	registryErr error
	deps        Dependencies
	logger      *slog.Logger
	events      *event.LoopEventWriter

	// Components — field-grouping sub-structs.
	cooks         cookTracker
	cmds          cmdProcessor
	completionBuf completionBuffer

	state             State
	registryStale     atomic.Bool
	registryFailCount int

	watcherWG          sync.WaitGroup
	shutdownOnce       sync.Once
	watcherCount       atomic.Int64
	dispatchGeneration atomic.Uint64

	bootstrapAttempts  int
	bootstrapExhausted bool
	bootstrapInFlight  *cookHandle

	orders               OrdersFile
	ordersLoaded         bool
	modelLimits          modelLimitState
	schedulePromoted     bool      // set when consumeOrdersNext promotes after a schedule dispatch
	scheduleNothingUntil time.Time // cooldown: suppress schedule re-spawn until this time
	lastPromotionError   string    // latest scheduler-output validation issue to inject into next schedule prompt

	activeSummary  mise.ActiveSummary
	recentHistory  []mise.HistoryItem
	mergeQueue     *MergeQueue
	publishedState atomic.Pointer[LoopState]

	lastStatus statusfile.Status

	// V2 canonical state — event-sourced pipeline.
	canonical             state.State
	canonicalLoaded       bool
	effectLedger          *reducer.EffectLedger
	appliedMutations      reducer.AppliedMutationRegistry
	eventCounter          atomic.Uint64
	canonicalMutationOnce sync.Once
	canonicalMutations    *CanonicalMutationExecutor
	projectionDirty       bool

	reconciledFailures []reconciledFailure
	lastMiseWarnings   []string

	lastSyncDegradedReason string
	lastSyncDegradedAt     time.Time

	lastLoopFailure *LoopFailureEnvelope

	// Test hooks — nil in production. These allow tests to simulate crashes
	// at specific points in the state-persistence pipeline.
	TestFlushBarrier      func() // called between file writes in flushState()
	TestControlAckBarrier func() // called between command processing and ack write in processControlCommands()
}
