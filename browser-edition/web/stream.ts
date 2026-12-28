import type { ApiResult } from "./types";

export const RESUME_TOKEN_KEY = "truco-browser-resume-token";

export function saveResumeToken(token: string): void {
  const clean = token.trim();
  if (!clean) return;
  try {
    localStorage.setItem(RESUME_TOKEN_KEY, clean);
  } catch {
    // ignore storage errors (private mode / quota)
  }
}

export function loadResumeToken(): string {
  try {
    return (localStorage.getItem(RESUME_TOKEN_KEY) || "").trim();
  } catch {
    return "";
  }
}

export function clearResumeToken(): void {
  try {
    localStorage.removeItem(RESUME_TOKEN_KEY);
  } catch {
    // ignore
  }
}

export type StreamStatus = "idle" | "connecting" | "open" | "error";

export interface StreamControllerOptions {
  sessionId: string;
  getLastRev: () => string;
  onState: (payload: ApiResult) => void;
  onClosed: () => void;
  onStatusChange?: (status: StreamStatus) => void;
  createEventSource?: (url: string) => EventSource;
}

export interface StreamController {
  readonly status: StreamStatus;
  start(): void;
  stop(): void;
}

export function buildStreamUrl(sessionId: string, lastRev: string): string {
  const params = new URLSearchParams();
  params.set("session_id", sessionId);
  params.set("slim", "1");
  if (lastRev) {
    params.set("last_rev", lastRev);
  }
  return `/api/stream?${params.toString()}`;
}

export function createStreamController(options: StreamControllerOptions): StreamController {
  let es: EventSource | null = null;
  let status: StreamStatus = "idle";
  let stopped = true;
  let retryAttempt = 0;
  let retryTimer: number | null = null;

  const setStatus = (next: StreamStatus): void => {
    if (status === next) return;
    status = next;
    options.onStatusChange?.(next);
  };

  const clearRetry = (): void => {
    if (retryTimer !== null) {
      window.clearTimeout(retryTimer);
      retryTimer = null;
    }
  };

  const connect = (): void => {
    if (stopped || !options.sessionId) return;
    if (typeof EventSource === "undefined" && !options.createEventSource) {
      setStatus("error");
      return;
    }
    const url = buildStreamUrl(options.sessionId, options.getLastRev());
    setStatus("connecting");
    try {
      const factory = options.createEventSource ?? ((u: string) => new EventSource(u));
      es = factory(url);
    } catch {
      setStatus("error");
      scheduleReconnect();
      return;
    }
    es.onopen = () => {
      retryAttempt = 0;
      setStatus("open");
    };
    es.addEventListener("state", (ev: Event) => {
      const msg = ev as MessageEvent<string>;
      try {
        const parsed = JSON.parse(String(msg.data || "{}")) as ApiResult;
        if (parsed && typeof parsed === "object") {
          options.onState(parsed);
        }
      } catch {
        // ignore malformed frame
      }
    });
    es.addEventListener("closed", () => {
      stop();
      options.onClosed();
    });
    es.onerror = () => {
      if (stopped) return;
      es?.close();
      es = null;
      setStatus("error");
      scheduleReconnect();
    };
  };

  const scheduleReconnect = (): void => {
    clearRetry();
    if (stopped) return;
    const delayMs = Math.min(15000, 1000 * Math.pow(2, Math.min(retryAttempt, 4)));
    retryAttempt++;
    retryTimer = window.setTimeout(connect, delayMs);
  };

  const stop = (): void => {
    stopped = true;
    clearRetry();
    if (es) {
      es.close();
      es = null;
    }
    setStatus("idle");
  };

  return {
    get status() {
      return status;
    },
    start() {
      if (!stopped) return;
      stopped = false;
      retryAttempt = 0;
      connect();
    },
    stop,
  };
}
