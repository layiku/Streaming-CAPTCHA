import React, { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { getAuditLog } from "../api";

const PAGE = 50;

export default function AuditLog() {
  const [offset, setOffset] = useState(0);
  const [filterAction, setFilterAction] = useState("");
  const [filterActor, setFilterActor] = useState("");

  const { data, isLoading } = useQuery({
    queryKey: ["audit", offset],
    queryFn: () => getAuditLog(PAGE, offset),
    refetchInterval: 10_000,
  });

  const entries = (data?.entries ?? []).filter(
    (e) =>
      (!filterAction || e.action.includes(filterAction)) &&
      (!filterActor || e.actor.includes(filterActor))
  );

  return (
    <div className="space-y-4">
      <h2 className="text-lg font-semibold">Audit Log</h2>

      {/* Filters */}
      <div className="flex gap-3">
        <input
          value={filterAction}
          onChange={(e) => setFilterAction(e.target.value)}
          placeholder="Filter by action…"
          className="px-3 py-1.5 bg-gray-800 border border-gray-700 rounded text-xs text-white focus:outline-none focus:ring-1 focus:ring-indigo-500"
        />
        <input
          value={filterActor}
          onChange={(e) => setFilterActor(e.target.value)}
          placeholder="Filter by actor…"
          className="px-3 py-1.5 bg-gray-800 border border-gray-700 rounded text-xs text-white focus:outline-none focus:ring-1 focus:ring-indigo-500"
        />
      </div>

      <div className="bg-gray-900 rounded-xl border border-gray-800 overflow-hidden">
        <table className="w-full text-xs">
          <thead>
            <tr className="border-b border-gray-800 text-gray-500">
              <th className="px-4 py-2 text-left">Timestamp</th>
              <th className="px-4 py-2 text-left">Actor</th>
              <th className="px-4 py-2 text-left">Action</th>
              <th className="px-4 py-2 text-left">Target</th>
              <th className="px-4 py-2 text-left">Result</th>
              <th className="px-4 py-2 text-left">IP</th>
            </tr>
          </thead>
          <tbody>
            {isLoading && (
              <tr>
                <td colSpan={6} className="px-4 py-6 text-center text-gray-600">
                  Loading…
                </td>
              </tr>
            )}
            {entries.map((e, i) => (
              <tr key={i} className="border-b border-gray-800/50 hover:bg-gray-800/30">
                <td className="px-4 py-1.5 font-mono text-gray-500">
                  {e.timestamp.replace("T", " ").slice(0, 19)}
                </td>
                <td className="px-4 py-1.5">{e.actor}</td>
                <td className="px-4 py-1.5">
                  <span className="px-1.5 py-0.5 bg-gray-800 rounded text-indigo-300">
                    {e.action}
                  </span>
                </td>
                <td className="px-4 py-1.5 text-gray-400 font-mono">
                  {e.target || "—"}
                </td>
                <td
                  className={`px-4 py-1.5 ${e.result === "success" ? "text-green-400" : "text-red-400"}`}
                >
                  {e.result}
                </td>
                <td className="px-4 py-1.5 text-gray-500">{e.remoteIP}</td>
              </tr>
            ))}
            {!isLoading && entries.length === 0 && (
              <tr>
                <td colSpan={6} className="px-4 py-6 text-center text-gray-600">
                  No entries
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {/* Pagination */}
      <div className="flex gap-3 items-center text-xs text-gray-500">
        <button
          onClick={() => setOffset(Math.max(0, offset - PAGE))}
          disabled={offset === 0}
          className="px-3 py-1 bg-gray-800 rounded disabled:opacity-40 hover:bg-gray-700"
        >
          ← Prev
        </button>
        <span>Offset {offset}</span>
        <button
          onClick={() => setOffset(offset + PAGE)}
          disabled={(data?.total ?? 0) < PAGE}
          className="px-3 py-1 bg-gray-800 rounded disabled:opacity-40 hover:bg-gray-700"
        >
          Next →
        </button>
      </div>
    </div>
  );
}
