// WebSocket client with exponential back-off reconnection.
import { useAppStore } from "./store";

let socket: WebSocket | null = null;
let retryDelay = 1000;
let stopped = false;

export function startWS(): void {
  stopped = false;
  connect();
}

export function stopWS(): void {
  stopped = true;
  socket?.close();
  socket = null;
}

function connect(): void {
  if (stopped) return;

  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  const url = `${proto}//${location.host}/console/ws`;
  socket = new WebSocket(url);

  socket.onopen = () => {
    retryDelay = 1000;
    useAppStore.getState().setWsConnected(true);
  };

  socket.onmessage = (ev) => {
    try {
      const msg = JSON.parse(ev.data as string) as {
        type: string;
        data: unknown;
      };
      if (msg.type === "metrics") {
        useAppStore.getState().pushMetrics(msg.data as import("./store").MetricsData);
      }
    } catch {
      // ignore parse errors
    }
  };

  socket.onclose = () => {
    useAppStore.getState().setWsConnected(false);
    if (!stopped) {
      setTimeout(() => {
        retryDelay = Math.min(retryDelay * 2, 30_000);
        connect();
      }, retryDelay);
    }
  };

  socket.onerror = () => socket?.close();
}
