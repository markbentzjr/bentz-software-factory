import { useState } from "react";
import { Cpu } from "lucide-react";
import { useConfig, useSetModelAssignment } from "~/client/config";
import { useSendControl, useSnapshot } from "~/client/hooks";
import type { ModelAssignmentStatus, ModelOption, ModelRole } from "~/client/types";

const maxConcurrencyOptions = [1, 2, 3, 4];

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

function ModelAssignmentCard({
  assignment,
  options,
  disabled,
  queued,
  onSelect,
}: {
  assignment: ModelAssignmentStatus;
  options: ModelOption[];
  disabled: boolean;
  queued: boolean;
  onSelect: (role: ModelRole, model: string) => void;
}) {
  const roleNumber = assignment.role === "scheduler" ? "S" : assignment.role.slice(-1);
  let state: "paused" | "fallback" | "ready" = "ready";
  let status = "Ready for dispatch";
  if (assignment.paused) {
    state = "paused";
    status = `Paused until ${formatModelTime(assignment.retry_at)}`;
  } else if (assignment.primary_cooling_down) {
    state = "fallback";
    status = "Primary limited · fallback eligible";
  }

  return (
    <article
      className={`model-assignment-card ${state} ${assignment.role === "scheduler" ? "scheduler" : ""}`}
    >
      <header className="model-assignment-header">
        <span className="model-assignment-index" aria-hidden="true">
          {roleNumber}
        </span>
        <div className="model-assignment-title">
          <h2>{assignment.label}</h2>
          <span>
            {assignment.role === "scheduler" ? "Planning and recovery" : "Independent worker slot"}
          </span>
        </div>
        <span className={`model-assignment-state ${state}`} role="status">
          <span className="model-assignment-state-dot" />
          {status}
        </span>
      </header>

      <label className="model-routing-label" htmlFor={`model-${assignment.role}`}>
        Primary model
      </label>
      <select
        id={`model-${assignment.role}`}
        className="model-routing-select"
        aria-label={`${assignment.label} model`}
        aria-describedby={`fallbacks-${assignment.role}`}
        value={assignment.model}
        disabled={disabled}
        onChange={(event) => onSelect(assignment.role, event.currentTarget.value)}
      >
        {options.map((option) => (
          <option key={option.model} value={option.model}>
            {option.label}
          </option>
        ))}
      </select>

      <div
        className="model-assignment-fallbacks"
        id={`fallbacks-${assignment.role}`}
        role="group"
        aria-label={`${assignment.label} fallback order`}
      >
        <span>Fallback order</span>
        <ol>
          {assignment.fallbacks.map((model) => (
            <li key={model}>{modelLabel(model, options)}</li>
          ))}
          {assignment.fallbacks.length === 0 ? <li>No fallback models configured</li> : null}
        </ol>
      </div>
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
  const modelChange = useSetModelAssignment();
  const [queuedRole, setQueuedRole] = useState<ModelRole | null>(null);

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

  return (
    <section className="model-routing model-routing--page" aria-label="Per-role model routing">
      <div className="model-routing-controls">
        <div className="model-routing-heading">Five independent routes</div>
        <div className="model-assignment-grid">
          {config.model_assignments.map((assignment) => (
            <ModelAssignmentCard
              key={assignment.role}
              assignment={assignment}
              options={config.model_options}
              disabled={modelChange.isPending}
              queued={queuedRole === assignment.role}
              onSelect={(role, model) => {
                setQueuedRole(null);
                modelChange.mutate({ role, model }, { onSuccess: () => setQueuedRole(role) });
              }}
            />
          ))}
        </div>
        <div className="model-routing-detail">
          A rate-limited route moves through its own fallback order. If every model pool is cooling
          down, that role waits for the earliest reset while the other available roles continue.
        </div>
        {modelChange.isPending ? (
          <div className="model-routing-detail" role="status">
            Saving model assignment...
          </div>
        ) : null}
        {modelChange.error ? (
          <div className="model-routing-error" role="alert">
            {modelChange.error.message}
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
        <div className="models-page-status">FIVE ROLES / INDEPENDENT FALLBACKS</div>
      </header>
      <div className="models-settings-scroll">
        <section className="models-settings-intro">
          <div className="models-settings-eyebrow">SCHEDULER / AI 1-4</div>
          <h1>Assign a model to every seat.</h1>
          <p>
            Choose a primary model independently for the Scheduler and four AI slots. Each route
            keeps its own fallback order, and a rate-limited route pauses without blocking the
            others.
          </p>
        </section>
        <AgentConcurrencyControl />
        <ModelRoutingControl />
      </div>
    </main>
  );
}
