import { create } from "zustand";

export interface MetricsData {
  activeSessions: number;
  validationsPerSec: number;
  passRate: number;
  poolEpoch: number;
  timestamp: number;
}

export interface AuthState {
  csrf: string;
  role: string;
  username: string;
}

interface MetricsPoint extends MetricsData {
  time: number;
}

interface AppState {
  auth: AuthState | null;
  latestMetrics: MetricsData | null;
  metricsHistory: MetricsPoint[]; // last 60 points
  wsConnected: boolean;

  setAuth: (a: AuthState | null) => void;
  pushMetrics: (m: MetricsData) => void;
  setWsConnected: (v: boolean) => void;
}

export const useAppStore = create<AppState>((set) => ({
  auth: null,
  latestMetrics: null,
  metricsHistory: [],
  wsConnected: false,

  setAuth: (a) => set({ auth: a }),

  pushMetrics: (m) =>
    set((s) => {
      const point: MetricsPoint = { ...m, time: m.timestamp };
      const history = [...s.metricsHistory, point].slice(-60);
      return { latestMetrics: m, metricsHistory: history };
    }),

  setWsConnected: (v) => set({ wsConnected: v }),
}));
