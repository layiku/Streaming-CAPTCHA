import React from "react";
import {
  LineChart,
  Line,
  XAxis,
  YAxis,
  Tooltip,
  ResponsiveContainer,
  BarChart,
  Bar,
} from "recharts";
import { useAppStore } from "../store";

function StatCard({
  label,
  value,
  color = "text-white",
}: {
  label: string;
  value: string | number;
  color?: string;
}) {
  return (
    <div className="bg-gray-900 rounded-xl border border-gray-800 p-4">
      <p className="text-xs text-gray-500 mb-1">{label}</p>
      <p className={`text-2xl font-bold ${color}`}>{value}</p>
    </div>
  );
}

export default function Dashboard() {
  const { latestMetrics, metricsHistory, wsConnected } = useAppStore();

  const pct = (v: number) => `${(v * 100).toFixed(1)}%`;

  // Build histogram buckets for pass-rate distribution (last 60 points).
  const buckets = [0, 0, 0, 0, 0]; // 0-20, 20-40, 40-60, 60-80, 80-100
  metricsHistory.forEach(({ passRate }) => {
    buckets[Math.min(4, Math.floor(passRate * 5))]++;
  });
  const histData = ["0–20%", "20–40%", "40–60%", "60–80%", "80–100%"].map(
    (name, i) => ({ name, count: buckets[i] })
  );

  const chartData = metricsHistory.map((p) => ({
    t: new Date(p.time).toLocaleTimeString(),
    pass: +(p.passRate * 100).toFixed(1),
    vps: +p.validationsPerSec.toFixed(2),
  }));

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-semibold">Dashboard</h2>
        <span
          className={`text-xs px-2 py-1 rounded-full ${wsConnected ? "bg-green-900 text-green-300" : "bg-red-900 text-red-300"}`}
        >
          {wsConnected ? "● Live" : "○ Disconnected"}
        </span>
      </div>

      {/* Stat cards */}
      <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
        <StatCard
          label="Active Sessions"
          value={latestMetrics?.activeSessions ?? "—"}
          color="text-indigo-400"
        />
        <StatCard
          label="Pass Rate"
          value={latestMetrics ? pct(latestMetrics.passRate) : "—"}
          color="text-green-400"
        />
        <StatCard
          label="Validations/s"
          value={latestMetrics?.validationsPerSec.toFixed(2) ?? "—"}
        />
        <StatCard
          label="Pool Epoch"
          value={latestMetrics?.poolEpoch ?? "—"}
          color="text-yellow-400"
        />
      </div>

      {/* Pass rate over time */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 p-4">
        <p className="text-xs text-gray-500 mb-3">Pass Rate % (last 60s)</p>
        <ResponsiveContainer width="100%" height={160}>
          <LineChart data={chartData}>
            <XAxis dataKey="t" tick={{ fontSize: 10 }} interval="preserveEnd" />
            <YAxis domain={[0, 100]} tick={{ fontSize: 10 }} />
            <Tooltip
              contentStyle={{ background: "#1f2937", border: "none", fontSize: 11 }}
            />
            <Line
              type="monotone"
              dataKey="pass"
              stroke="#6366f1"
              dot={false}
              strokeWidth={2}
            />
          </LineChart>
        </ResponsiveContainer>
      </div>

      {/* Pass-rate histogram */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 p-4">
        <p className="text-xs text-gray-500 mb-3">
          Pass Rate Distribution (sample window)
        </p>
        <ResponsiveContainer width="100%" height={120}>
          <BarChart data={histData}>
            <XAxis dataKey="name" tick={{ fontSize: 10 }} />
            <YAxis allowDecimals={false} tick={{ fontSize: 10 }} />
            <Tooltip
              contentStyle={{ background: "#1f2937", border: "none", fontSize: 11 }}
            />
            <Bar dataKey="count" fill="#6366f1" radius={[3, 3, 0, 0]} />
          </BarChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}
