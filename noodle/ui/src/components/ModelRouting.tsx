import { useState } from "react";
import { Cpu } from "lucide-react";
import {
  useAddModelAgent,
  useConfig,
  useRemoveModelAgent,
  useUpdateModelAssignment,
} from "~/client/config";
import { useSendControl, useSnapshot } from "~/client/hooks";
import type {
  ModelAssignmentStatus,
  ModelAssignmentUpdate,
  ModelOption,
  ModelRole,
} from "~/client/types";

const maxConcurrencyOptions = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10];
const maxSubagentOptions = [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10];
const maxAgentCount = 10;

function formatModelTime(value?: string): string {
  if (!value) {
    return "time unavailable";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "time unavailable";
  }
  return date.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

function modelLabel(model: string, options: ModelOption[]): string {
  return options.find((option) => option.model === model)?.label ?? model;
}

function assignmentState(assignment: ModelAssignmentStatus): {
  state: "paused" | "fallback" | "ready" | "disabled";
  status: string;
} {
  if (assignment.disabled) {
    return { state: "disabled", status: "Disabled — no new dispatch" };
  }
  if (assignment.paused) {
    return { state: "paused", status: `Paused until ${formatModelTime(assignment.retry_at)}` };
  }
  if (assignment.primary_cooling_down) {
    return { state: "fallback", status: "Primary limited · fallback eligible" };
  }
  return { state: "ready", status: "Ready for dispatch" };
}

// buildUpdate merges a patch over the assignment's current fields so the
// full-replacement PUT keeps unrelated settings intact. Inherited profiles
// send no model fields; the server resolves routing.defaults for them.
function buildUpdate(
  assignment: ModelAssignmentStatus,
  patch: Partial<ModelAssignmentUpdate>,
): ModelAssignmentUpdate {
  const useDefaults = patch.use_defaults ?? assignment.use_defaults;
  const update: ModelAssignmentUpdate = {
    disabled: patch.disabled ?? assignment.disabled,
    use_defaults: useDefaults,
    max_subagents: patch.max_subagents ?? assignment.max_subagents,
  };
  if (!useDefaults) {
    update.model = patch.model ?? assignment.model;
    // A new primary without an explicit fallback list asks the server to
    // derive the full chain for that model.
    update.fallbacks = patch.fallbacks ?? (patch.model ? undefined : assignment.fallbacks);
  }
  return update;
}

function ModelAssignmentCard({
  assignment,
  options,
  busy,
  queued,
  onUpdate,
  onRemove,
}: {
  assignment: ModelAssignmentStatus;
  options: ModelOption[];
  busy: boolean;
  queued: boolean;
  onUpdate: (role: ModelRole, update: ModelAssignmentUpdate) => void;
  onRemove?: (role: ModelRole) => void;
}) {
  const isScheduler = assignment.role === "scheduler";
  const roleNumber = isScheduler ? "S" : assignment.role.slice("ai-".length);
  const { state, status } = assignmentState(assignment);
  const modelSelectDisabled = busy || assignment.disabled || assignment.use_defaults;

  return (
    <article
      className={`model-assignment-card ${state} ${isScheduler ? "scheduler" : ""}`}
    >
      <header className="model-assignment-header">
        <span className="model-assignment-index" aria-hidden="true">
          {roleNumber}
        </span>
        <div className="model-assignment-title">
          <h2>{assignment.label}</h2>
          <span>{isScheduler ? "Planning and recovery" : "Independent worker slot"}</span>
        </div>
        <span className={`model-assignment-state ${state}`} role="status">
          <span className="model-assignment-state-dot" />
          {status}
        </span>
      </header>

      {!isScheduler ? (
        <div className="model-assignment-flags">
          <label className="model-assignment-flag">
            <input
              type="checkbox"
              aria-label={`${assignment.label} enabled`}
              checked={!assignment.disabled}
              disabled={busy}
              onChange={(event) =>
                onUpdate(
                  assignment.role,
                  buildUpdate(assignment, { disabled: !event.currentTarget.checked }),
                )
              }
            />
            Enabled
          </label>
          <label className="model-assignment-flag">
            <input
              type="checkbox"
              aria-label={`${assignment.label} inherit defaults`}
              checked={assignment.use_defaults}
              disabled={busy || assignment.disabled}
              onChange={(event) =>
                onUpdate(
                  assignment.role,
                  buildUpdate(assignment, { use_defaults: event.currentTarget.checked }),
                )
              }
            />
            Inherit routing defaults
          </label>
        </div>
      ) : null}

      <label className="model-routing-label" htmlFor={`model-${assignment.role}`}>
        Primary model
      </label>
      <select
        id={`model-${assignment.role}`}
        className="model-routing-select"
        aria-label={`${assignment.label} model`}
        aria-describedby={`fallbacks-${assignment.role}`}
        value={assignment.model}
        disabled={modelSelectDisabled}
        onChange={(event) =>
          onUpdate(
            assignment.role,
            buildUpdate(assignment, {
              model: event.currentTarget.value,
              use_defaults: false,
              fallbacks: undefined,
            }),
          )
        }
      >
        {options.map((option) => (
          <option key={option.model} value={option.model}>
            {option.label}
          </option>
        ))}
      </select>
      {assignment.use_defaults ? (
        <div className="model-routing-detail">Inheriting the configured routing defaults.</div>
      ) : null}

      <div
        className="model-assignment-fallbacks"
        id={`fallbacks-${assignment.role}`}
        role="group"
        aria-label={`${assignment.label} fallback order`}
      >
        <span>Fallback order</span>
        <ol>
          {assignment.fallbacks.map((model) => (
            <li key={model}>
              {modelLabel(model, options)}
              <button
                type="button"
                className="model-fallback-remove"
                aria-label={`Remove ${modelLabel(model, options)} from ${assignment.label} fallbacks`}
                disabled={modelSelectDisabled}
                onClick={() =>
                  onUpdate(
                    assignment.role,
                    buildUpdate(assignment, {
                      fallbacks: assignment.fallbacks.filter(
                        (fallback) => fallback !== model,
                      ),
                    }),
                  )
                }
              >
                ×
              </button>
            </li>
          ))}
          {assignment.fallbacks.length === 0 ? <li>No fallback</li> : null}
        </ol>
        <select
          className="model-routing-select model-fallback-add"
          aria-label={`${assignment.label} add fallback`}
          value=""
          disabled={modelSelectDisabled}
          onChange={(event) => {
            const model = event.currentTarget.value;
            if (!model) {
              return;
            }
            onUpdate(
              assignment.role,
              buildUpdate(assignment, {
                use_defaults: false,
                fallbacks: [...assignment.fallbacks, model],
              }),
            );
          }}
        >
          <option value="">Add fallback…</option>
          {options
            .filter(
              (option) =>
                option.model !== assignment.model &&
                !assignment.fallbacks.includes(option.model),
            )
            .map((option) => (
              <option key={option.model} value={option.model}>
                {option.label}
              </option>
            ))}
        </select>
      </div>

      {!isScheduler ? (
        <div className="model-assignment-footer">
          <div className="model-assignment-subagents">
            <label className="model-routing-label" htmlFor={`subagents-${assignment.role}`}>
              Max subagents per session
            </label>
            <select
              id={`subagents-${assignment.role}`}
              className="model-routing-select"
              aria-label={`${assignment.label} max subagents`}
              value={String(assignment.max_subagents)}
              disabled={busy || assignment.disabled}
              onChange={(event) =>
                onUpdate(
                  assignment.role,
                  buildUpdate(assignment, {
                    max_subagents: Number(event.currentTarget.value),
                  }),
                )
              }
            >
              {maxSubagentOptions.map((value) => (
                <option key={value} value={String(value)}>
                  {value === 0 ? "None" : value}
                </option>
              ))}
            </select>
          </div>
          {onRemove ? (
            <button
              type="button"
              className="model-assignment-remove"
              aria-label={`Remove ${assignment.label}`}
              disabled={busy}
              onClick={() => onRemove(assignment.role)}
            >
              Remove
            </button>
          ) : null}
        </div>
      ) : null}

      {queued ? (
        <div className="model-routing-notice" role="status">
          Saved. New work uses this route; active sessions keep their assigned model.
        </div>
      ) : null}
    </article>
  );
}

function AgentConcurrencyControl() {
  const snapshot = useSnapshot();
  const concurrencyChange = useSendControl();

  if (!snapshot.data) {
    return (
      <div className="model-concurrency-unavailable" role={snapshot.error ? "alert" : "status"}>
        {snapshot.error
          ? `Agent limit unavailable. ${snapshot.error.message}`
          : "Loading current agent limit..."}
      </div>
    );
  }

  return (
    <section className="model-concurrency-control" aria-label="Agent concurrency">
      <div className="model-concurrency-copy">
        <div className="model-routing-heading">Live agent limit</div>
        <p className="model-routing-detail">
          Limits concurrent Noodle sessions, including the Scheduler. Lowering the limit does not
          stop sessions already running. A restart restores the value from .noodle.toml.
        </p>
      </div>
      <div className="model-concurrency-field">
        <label className="model-routing-label" htmlFor="agent-concurrency">
          Maximum concurrent agents
        </label>
        <select
          id="agent-concurrency"
          className="model-routing-select"
          value={String(snapshot.data.max_concurrency)}
          disabled={concurrencyChange.isPending}
          onChange={(event) =>
            concurrencyChange.mutate({
              action: "set-max-concurrency",
              value: event.currentTarget.value,
            })
          }
        >
          {maxConcurrencyOptions.some((value) => value === snapshot.data.max_concurrency) ? null : (
            <option value={String(snapshot.data.max_concurrency)}>
              {snapshot.data.max_concurrency} (current)
            </option>
          )}
          {maxConcurrencyOptions.map((value) => (
            <option key={value} value={String(value)}>
              {value} {value === 1 ? "agent" : "agents"}
            </option>
          ))}
        </select>
      </div>
      {concurrencyChange.isPending ? (
        <div className="model-concurrency-feedback" role="status">
          Applying agent limit...
        </div>
      ) : null}
      {concurrencyChange.error ? (
        <div className="model-concurrency-feedback model-routing-error" role="alert">
          {concurrencyChange.error.message}
        </div>
      ) : null}
    </section>
  );
}

export function ModelRoutingControl() {
  const { data: config, error, isLoading } = useConfig();
  const updateAssignment = useUpdateModelAssignment();
  const addAgent = useAddModelAgent();
  const removeAgent = useRemoveModelAgent();
  const [queuedRole, setQueuedRole] = useState<ModelRole | null>(null);
  const busy = updateAssignment.isPending || addAgent.isPending || removeAgent.isPending;
  const mutationError = updateAssignment.error ?? addAgent.error ?? removeAgent.error;

  if (isLoading) {
    return (
      <div className="model-routing model-routing--page" role="status">
        Loading model routing...
      </div>
    );
  }
  if (!config) {
    return error ? (
      <div className="model-routing-error model-routing-error--page" role="alert">
        Model routing unavailable. {error.message}
      </div>
    ) : null;
  }
  if (config.provider !== "devin" || config.model_options.length === 0) {
    return (
      <div className="model-routing-unavailable" role="status">
        Model routing controls are currently available for Devin projects.
      </div>
    );
  }

  const agentCount = config.model_assignments.filter((a) => a.role !== "scheduler").length;
  const onUpdate = (role: ModelRole, update: ModelAssignmentUpdate) => {
    setQueuedRole(null);
    updateAssignment.mutate({ role, update }, { onSuccess: () => setQueuedRole(role) });
  };

  return (
    <section className="model-routing model-routing--page" aria-label="Per-role model routing">
      <div className="model-routing-controls">
        <div className="model-routing-heading">Independent routes</div>
        <div className="model-assignment-grid">
          {config.model_assignments.map((assignment) => (
            <ModelAssignmentCard
              key={assignment.role}
              assignment={assignment}
              options={config.model_options}
              busy={busy}
              queued={queuedRole === assignment.role}
              onUpdate={onUpdate}
              onRemove={
                assignment.role === "scheduler"
                  ? undefined
                  : (role) => {
                      setQueuedRole(null);
                      removeAgent.mutate({ role });
                    }
              }
            />
          ))}
        </div>
        {agentCount < maxAgentCount ? (
          <button
            type="button"
            className="model-assignment-add"
            disabled={busy}
            onClick={() => {
              setQueuedRole(null);
              addAgent.mutate();
            }}
          >
            Add agent profile ({agentCount}/{maxAgentCount})
          </button>
        ) : null}
        <div className="model-routing-detail">
          A rate-limited route moves through its own fallback order. If every model pool is cooling
          down, that role waits for the earliest reset while the other available roles continue.
        </div>
        {busy ? (
          <div className="model-routing-detail" role="status">
            Saving model assignment...
          </div>
        ) : null}
        {mutationError ? (
          <div className="model-routing-error" role="alert">
            {mutationError.message}
          </div>
        ) : null}
        {error ? (
          <div className="model-routing-error" role="alert">
            {error.message}
          </div>
        ) : null}
      </div>

      <div
        className="model-pool-status model-routing-pools"
        role="group"
        aria-label="Model pool capacity and rate limits"
      >
        <div className="model-routing-key">Pool capacity and rate limits</div>
        {config.model_pools.length === 0 ? (
          <div className="model-routing-detail">Noodle has not reported pool capacity yet.</div>
        ) : (
          config.model_pools.map((pool) => {
            const limited = pool.cooling_down;
            const full = pool.active >= pool.max_concurrent;
            let state = "ready";
            let status = "Available";
            if (limited) {
              state = "limited";
              const prefix = pool.cooldown_estimated ? "Estimated cooldown" : "Rate-limited";
              status = `${prefix} until ${formatModelTime(pool.cooldown_until)}`;
            } else if (full) {
              state = "full";
              status = "At concurrency cap";
            }
            const limitDetail =
              pool.last_error && pool.last_error.length > 120
                ? `${pool.last_error.slice(0, 120)}...`
                : pool.last_error;
            return (
              <div className={`model-pool-row ${state}`} key={pool.key} role="status">
                <span className="model-pool-name">{pool.label}</span>
                <span className="model-pool-count">
                  {pool.active}/{pool.max_concurrent}
                </span>
                <span className="model-pool-state">{status}</span>
                {pool.last_error ? (
                  <span className="model-pool-error" title={pool.last_error}>
                    {limited ? "Rate limit" : "Last rate limit"} ·{" "}
                    {formatModelTime(pool.last_rate_limit_at)}: {limitDetail}
                  </span>
                ) : null}
              </div>
            );
          })
        )}
        <div className="model-routing-detail">
          Pool caps apply across this Noodle project, including the scheduler. Other sessions on the
          same Devin account can still use quota.
        </div>
      </div>
    </section>
  );
}

export function ModelsPage() {
  return (
    <main className="models-settings-page">
      <header className="feed-header">
        <div className="feed-title">
          <Cpu size={15} aria-hidden="true" />
          Models
        </div>
        <div className="models-page-status">SCHEDULER / UP TO 10 AI PROFILES</div>
      </header>
      <div className="models-settings-scroll">
        <section className="models-settings-intro">
          <div className="models-settings-eyebrow">SCHEDULER / AI 1-10</div>
          <h1>Assign a model to every seat.</h1>
          <p>
            Choose a primary model independently for the Scheduler and up to ten AI worker
            profiles — or let a profile inherit the routing defaults. Each route keeps its own
            fallback order, and a rate-limited route pauses without blocking the others.
          </p>
        </section>
        <AgentConcurrencyControl />
        <ModelRoutingControl />
      </div>
    </main>
  );
}
