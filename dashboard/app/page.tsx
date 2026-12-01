"use client";
import { useCallback, useEffect, useState } from "react";
type Row = {
  id: string;
  at: string;
  provider: string;
  status: number;
  latency_ms: number;
  overhead_ms: number;
  attempts: number;
  cached: boolean;
  stream: boolean;
  cost: number;
  usage_known: boolean;
};
type Overview = {
  summary: {
    requests: number;
    success_rate: number;
    cache_hit_rate: number;
    p99_ms: number;
    p99_overhead_ms: number;
    cost: number;
    saved: number;
    fallbacks: number;
    unknown_usage: number;
  };
  requests: Row[];
  dropped_events: number;
  generated_at: string;
};
const money = (n: number) => "$" + n.toFixed(6);
export default function Home() {
  const [data, setData] = useState<Overview | null>(null),
    [signedIn, setSignedIn] = useState(false),
    [loading, setLoading] = useState(true),
    [error, setError] = useState("");
  const [password, setPassword] = useState(""),
    [tab, setTab] = useState("overview"),
    [prompt, setPrompt] = useState(
      "Explain how provider fallback improves reliability."
    ),
    [stream, setStream] = useState(true),
    [cache, setCache] = useState(false),
    [busy, setBusy] = useState(false),
    [answer, setAnswer] = useState(""),
    [route, setRoute] = useState(""),
    [filter, setFilter] = useState("all");
  const refresh = useCallback(async () => {
    try {
      const res = await fetch("/api/overview");
      const body = await res.json();
      if (res.status === 401) {
        setSignedIn(false);
        setData(null);
        return;
      }
      setSignedIn(true);
      if (!res.ok) throw new Error(body.error);
      setData(body);
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to load analytics");
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    void refresh();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void refresh();
    }, 10000);
    return () => clearInterval(timer);
  }, [refresh]);
  async function login(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const res = await fetch("/api/session", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ password }),
      });
      const body = await res.json();
      if (!res.ok) throw new Error(body.error);
      setPassword("");
      await refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : "Login failed");
    } finally {
      setBusy(false);
    }
  }
  async function run(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setAnswer("");
    setError("");
    setRoute("");
    try {
      const res = await fetch("/api/chat", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Switchboard-Cache": String(cache && !stream),
        },
        body: JSON.stringify({
          model: "switchboard",
          messages: [{ role: "user", content: prompt }],
          stream,
        }),
      });
      if (!res.ok) {
        const b = await res.json();
        throw new Error(
          typeof b.error === "string"
            ? b.error
            : b.error?.message || "Request failed"
        );
      }
      setRoute(
        `${res.headers.get("X-Switchboard-Provider")} · cache ${res.headers.get(
          "X-Switchboard-Cache"
        )}`
      );
      if (!stream) {
        const b = await res.json();
        setAnswer(
          b.choices?.[0]?.message?.content || JSON.stringify(b, null, 2)
        );
      } else {
        const reader = res.body?.getReader();
        if (!reader) throw new Error("Empty response");
        const decoder = new TextDecoder();
        let buffer = "",
          complete = false;
        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const lines = buffer.split("\n");
          buffer = lines.pop() || "";
          for (const line of lines) {
            if (!line.startsWith("data:")) continue;
            const raw = line.slice(5).trim();
            if (raw === "[DONE]") {
              complete = true;
              continue;
            }
            if (!raw) continue;
            const chunk = JSON.parse(raw);
            const text = chunk.choices?.[0]?.delta?.content;
            if (text) setAnswer((a) => a + text);
          }
        }
        if (!complete)
          throw new Error(
            "Stream ended before completion. Partial output is shown."
          );
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Request failed");
    } finally {
      setBusy(false);
      void refresh();
    }
  }
  if (loading)
    return (
      <main className="login">
        <div className="brand">▥ Switchboard</div>
        <p>Connecting to your gateway…</p>
      </main>
    );
  if (!signedIn)
    return (
      <main className="login">
        <div className="login-card">
          <span className="eyebrow">YOUR MODELS. ONE ENDPOINT.</span>
          <h1>▥ Switchboard</h1>
          <p>The control room for your AI traffic.</p>
          <form onSubmit={login}>
            <label htmlFor="password">Dashboard password</label>
            <input
              id="password"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
            <button disabled={busy}>
              {busy ? "Signing in…" : "Open control room →"}
            </button>
          </form>
          {error ? (
            <p role="alert" className="error">
              {error}
            </p>
          ) : null}
          <small>Set DASHBOARD_PASSWORD in your environment.</small>
        </div>
      </main>
    );
  const s = data?.summary;
  const rows = (data?.requests || []).filter(
    (r) =>
      filter === "all" || (filter === "errors" ? r.status !== 200 : r.cached)
  );
  return (
    <div className="shell">
      <aside>
        <a className="brand" href="/">
          ▥ Switchboard
        </a>
        <div className="workspace">
          <span className="dot" /> Self-hosted gateway{" "}
          <small>CONTROL PLANE</small>
        </div>
        <nav aria-label="Main navigation">
          {[
            ["overview", "◫", "Overview"],
            ["requests", "≋", "Request log"],
            ["playground", "⌘", "Playground"],
          ].map(([id, icon, label]) => (
            <button
              key={id}
              className={tab === id ? "active" : ""}
              onClick={() => setTab(id)}
            >
              <span>{icon}</span>
              {label}
            </button>
          ))}
        </nav>
        <div className="aside-bottom">
          <span className="eyebrow">SWITCHBOARD / V1</span>
          <p>
            Resilience at the edge.
            <br />
            Clarity at the core.
          </p>
          <button
            onClick={async () => {
              await fetch("/api/session", { method: "DELETE" });
              setSignedIn(false);
              setData(null);
            }}
          >
            Sign out ↗
          </button>
        </div>
      </aside>
      <main className="content">
        <header>
          <div className="breadcrumb">
            Workspace <span>/</span>{" "}
            {tab === "playground"
              ? "Playground"
              : tab === "requests"
              ? "Request log"
              : "Overview"}
          </div>
          <span className="live">
            <span className={"dot " + (error ? "warn" : "")} />
            {error ? "Connection issue" : "Connected"}
          </span>
        </header>
        <section className="page-heading">
          <div>
            <span className="eyebrow">GATEWAY INTELLIGENCE</span>
            <h1>
              {tab === "playground"
                ? "A direct line to your models."
                : tab === "requests"
                ? "Every request, accounted for."
                : "Your traffic. Under control."}
            </h1>
            <p>
              {tab === "playground"
                ? "Send a request through the same routing pipeline your applications use."
                : "Routing, reliability, and spend across your provider stack."}
            </p>
          </div>
          <button className="secondary" onClick={() => void refresh()}>
            ↻ Refresh
          </button>
        </section>
        {error ? (
          <div className="error" role="alert">
            {error}
          </div>
        ) : null}
        {data?.dropped_events ? (
          <div className="error">
            {data.dropped_events} analytics events were dropped. Metrics may be
            incomplete.
          </div>
        ) : null}
        {tab === "overview" ? (
          <>
            <div className="section-label">
              <span>LAST 24 HOURS</span>
              <span>Refreshes every 10 seconds</span>
            </div>
            <div className="metrics">
              {[
                [
                  "Total requests",
                  s?.requests.toLocaleString() ?? "—",
                  "Recorded gateway requests",
                ],
                [
                  "Success rate",
                  s ? `${s.success_rate.toFixed(2)}%` : "—",
                  "Completed responses",
                ],
                [
                  "p99 latency",
                  s ? `${s.p99_ms.toFixed(1)} ms` : "—",
                  "End-to-end gateway latency",
                ],
                [
                  "Estimated spend",
                  s ? money(s.cost) : "—",
                  "Based on configured token prices",
                ],
              ].map(([label, value, detail]) => (
                <article className="metric" key={label}>
                  <span>{label}</span>
                  <strong>{value}</strong>
                  <small>{detail}</small>
                </article>
              ))}
            </div>
            <div className="panels">
              <section className="panel">
                <div className="panel-heading">
                  <h2>Request latency</h2>
                  <span className="tag">Latest 50 requests</span>
                </div>
                {data?.requests.length ? (
                  <>
                    <div
                      className="chart"
                      role="img"
                      aria-label="Latency bars for the latest requests"
                    >
                      {[...data.requests].reverse().map((r) => (
                        <div
                          key={r.id}
                          title={`${r.latency_ms.toFixed(1)} ms · ${
                            r.provider
                          }`}
                          style={{
                            height: `${Math.max(
                              3,
                              (r.latency_ms /
                                Math.max(
                                  ...data.requests.map((v) => v.latency_ms),
                                  1
                                )) *
                                100
                            )}%`,
                          }}
                          className={
                            r.status !== 200
                              ? "failed"
                              : r.cached
                              ? "cached"
                              : ""
                          }
                        />
                      ))}
                    </div>
                    <div className="chart-labels">
                      <span>Earlier</span>
                      <span>Latest · each bar is one request</span>
                    </div>
                  </>
                ) : (
                  <div className="empty">
                    <span>↗</span>
                    <h3>Ready for your first request</h3>
                    <p>
                      Open the playground to send traffic through your gateway.
                    </p>
                    <button
                      className="secondary"
                      onClick={() => setTab("playground")}
                    >
                      Try the playground →
                    </button>
                  </div>
                )}
              </section>
              <section className="panel routing">
                <div className="panel-heading">
                  <h2>Efficiency</h2>
                  <span className="tag green">24h</span>
                </div>
                <div className="efficiency">
                  <span>Cache hit rate</span>
                  <strong>{s?.cache_hit_rate.toFixed(1) ?? "0"}%</strong>
                  <progress max="100" value={s?.cache_hit_rate || 0} />
                </div>
                <dl>
                  <div>
                    <dt>Estimated avoided cost</dt>
                    <dd>{money(s?.saved || 0)}</dd>
                  </div>
                  <div>
                    <dt>Retried / fallback requests</dt>
                    <dd>{s?.fallbacks || 0}</dd>
                  </div>
                  <div>
                    <dt>p99 processing overhead</dt>
                    <dd>{s?.p99_overhead_ms.toFixed(2) || "0"} ms</dd>
                  </div>
                  <div>
                    <dt>Unknown token usage</dt>
                    <dd>{s?.unknown_usage || 0}</dd>
                  </div>
                </dl>
                <p className="note">
                  Costs are estimates from reported tokens. Failed attempts may
                  incur unreported provider charges.
                </p>
              </section>
            </div>
          </>
        ) : null}
        {tab !== "playground" ? (
          <section className="panel request-panel">
            <div className="panel-heading">
              <h2>
                Recent requests <span className="muted">/ {rows.length}</span>
              </h2>
              <select
                aria-label="Filter requests"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              >
                <option value="all">All requests</option>
                <option value="errors">Errors</option>
                <option value="cached">Cache hits</option>
              </select>
            </div>
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <th>Request / time</th>
                    <th>Provider</th>
                    <th>Status</th>
                    <th>Latency</th>
                    <th>Delivery</th>
                    <th>Est. cost</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.id}>
                      <td>
                        <code>{r.id.slice(0, 12)}</code>
                        <small>{new Date(r.at).toLocaleTimeString()}</small>
                      </td>
                      <td>
                        {r.provider || "—"}
                        <small>{r.attempts} attempts</small>
                      </td>
                      <td>
                        <span
                          className={
                            "tag " + (r.status === 200 ? "green" : "red")
                          }
                        >
                          {r.status === 200 ? "✓" : "×"} {r.status}
                        </span>
                      </td>
                      <td>{r.latency_ms.toFixed(1)} ms</td>
                      <td>
                        {r.cached
                          ? "Cache hit"
                          : r.stream
                          ? "Stream"
                          : "Completion"}
                      </td>
                      <td>{r.usage_known ? money(r.cost) : "Unknown"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!rows.length ? (
                <p className="empty-row">No requests to display.</p>
              ) : null}
            </div>
          </section>
        ) : (
          <div className="playground">
            <form className="panel prompt" onSubmit={run}>
              <div className="panel-heading">
                <h2>Compose request</h2>
                <span className="tag">switchboard</span>
              </div>
              <label htmlFor="prompt">User message</label>
              <textarea
                id="prompt"
                value={prompt}
                onChange={(e) => setPrompt(e.target.value)}
                required
                maxLength={12000}
              />
              <label className="check">
                <input
                  type="checkbox"
                  checked={stream}
                  onChange={(e) => setStream(e.target.checked)}
                />{" "}
                Stream response
              </label>
              <label className="check">
                <input
                  type="checkbox"
                  checked={cache}
                  disabled={stream}
                  onChange={(e) => setCache(e.target.checked)}
                />{" "}
                Allow exact-response caching{" "}
                {stream ? "(disable streaming first)" : ""}
              </label>
              <button disabled={busy}>
                {busy ? "Routing request…" : "Send request ↗"}
              </button>
              <p className="note">
                The default stack uses mock providers. Connect real providers in
                config/providers.json.
              </p>
            </form>
            <section className="panel output">
              <div className="panel-heading">
                <h2>Response</h2>
                <span className="tag">{route || "Awaiting request"}</span>
              </div>
              <pre aria-live="polite">
                {answer || "Your response will appear here."}
              </pre>
            </section>
          </div>
        )}
        <footer>
          <span>Switchboard · OpenAI-compatible chat gateway</span>
          <span>
            {data
              ? `Updated ${new Date(data.generated_at).toLocaleTimeString()}`
              : "Waiting for telemetry"}
          </span>
        </footer>
      </main>
    </div>
  );
}
