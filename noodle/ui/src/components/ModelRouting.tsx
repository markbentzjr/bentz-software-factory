import { useState } from "react";
import { Cpu } from "lucide-react";
import { useConfig, useSetDefaultModel } from "~/client";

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

export function ModelRoutingControl() {
  const { data: config, error, isLoading } = useConfig();
  const modelChange = useSetDefaultModel();
  const [queued, setQueued] = useState(false);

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

  const options = config.model_options.some((option) => option.model === config.model)
    ? config.model_options
    : [{ model: config.model, label: `Current · ${config.model}` }, ...config.model_options];
  const priority = [config.model, ...config.fallbacks];
  const modelPools = config.model_pools;

  return (
    <section className="model-routing model-routing--page" aria-label="Model routing">
      <div className="model-routing-controls">
        <div className="model-routing-heading">Default and fallback priority</div>
        <label className="model-routing-label" htmlFor="default-model">
          Default for new work
        </label>
        <select
          id="default-model"
          className="model-routing-select"
          aria-label="Default model for new work"
          value={config.model}
          disabled={modelChange.isPending}
          onChange={(event) => {
            setQueued(false);
            modelChange.mutate(event.currentTarget.value, {
              onSuccess: () => setQueued(true),
            });
          }}
        >
          {options.map((option) => (
            <option key={option.model} value={option.model}>
              {option.label}
            </option>
          ))}
        </select>
        <div className="model-routing-key model-routing-priority-label">Priority for new work</div>
        <ol className="model-routing-priority" aria-label="Model priority">
          {priority.map((model, index) => {
            const pool = modelPools.find((candidate) => candidate.models.includes(model));
            return (
              <li key={model}>
                <span className="model-routing-rank">{index + 1}</span>
                <span className="model-routing-priority-model">
                  <span>{options.find((option) => option.model === model)?.label ?? model}</span>
                  <small>
                    {index === 0 ? "Primary" : "Fallback"}
                    {pool ? ` · ${pool.label} pool` : ""}
                  </small>
                </span>
              </li>
            );
          })}
        </ol>
        <div className="model-routing-detail">
          New selections apply to future scheduling. Active and queued work keeps its assigned
          model.
        </div>
        {config.temporary_override ? (
          <div className="model-routing-notice" role="status">
            Temporary for this run. Restart restores the project default.
          </div>
        ) : null}
        {queued ? (
          <div className="model-routing-notice" role="status">
            Queued for the next loop cycle.
          </div>
        ) : null}
        {modelChange.isPending ? (
          <div className="model-routing-detail" role="status">
            Queueing model change...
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
        {modelPools.length === 0 ? (
          <div className="model-routing-detail">Noodle has not reported pool capacity yet.</div>
        ) : (
          modelPools.map((pool) => {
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
          Pool caps apply to this Noodle project. Other sessions on the same Devin account can still
          use quota.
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
        <div className="models-page-status">MODEL ROUTING / DEVIN</div>
      </header>
      <div className="models-settings-scroll">
        <section className="models-settings-intro">
          <div className="models-settings-eyebrow">SCHEDULER / MODEL POLICY</div>
          <h1>Choose what Noodle tries first.</h1>
          <p>
            New work follows the priority order below. Pool caps prevent this project from
            overloading a model, while cooldowns keep limited models out of dispatch.
          </p>
        </section>
        <ModelRoutingControl />
      </div>
    </main>
  );
}
