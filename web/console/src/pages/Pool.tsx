import React, { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { getPool, swapPool, getAuditLog } from "../api";

export default function Pool() {
  const qc = useQueryClient();
  const [newPath, setNewPath] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [swapMsg, setSwapMsg] = useState("");

  const { data: pool } = useQuery({
    queryKey: ["pool"],
    queryFn: getPool,
    refetchInterval: 5000,
  });

  const { data: auditData } = useQuery({
    queryKey: ["audit-pool"],
    queryFn: () => getAuditLog(20, 0),
  });

  const swaps =
    auditData?.entries.filter((e) => e.action === "pool_swap") ?? [];

  const doSwap = useMutation({
    mutationFn: () => swapPool(newPath),
    onSuccess: (res) => {
      setSwapMsg(`Swap enqueued (epoch ${res.currentEpoch} → pending)`);
      setConfirm(false);
      setNewPath("");
      qc.invalidateQueries({ queryKey: ["pool"] });
      qc.invalidateQueries({ queryKey: ["audit-pool"] });
    },
    onError: (err: unknown) => {
      setSwapMsg((err as Error).message ?? "Swap failed");
      setConfirm(false);
    },
  });

  return (
    <div className="space-y-6">
      <h2 className="text-lg font-semibold">Pool</h2>

      {/* Status card */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 p-5 grid grid-cols-2 gap-4">
        {[
          ["Epoch", pool?.epoch ?? "—"],
          ["Frame Count", pool?.frameCount ?? "—"],
          ["Path", pool?.path ?? "—"],
          ["Swap Pending", pool?.swapPending ? "Yes" : "No"],
        ].map(([k, v]) => (
          <div key={String(k)}>
            <p className="text-xs text-gray-500">{k}</p>
            <p className="text-sm font-mono">{String(v)}</p>
          </div>
        ))}
      </div>

      {/* Manual swap */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 p-5 space-y-3">
        <h3 className="text-sm font-medium">Manual Swap</h3>
        <div className="flex gap-3">
          <input
            value={newPath}
            onChange={(e) => setNewPath(e.target.value)}
            placeholder="/data/pool/v2"
            className="flex-1 px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none focus:ring-2 focus:ring-indigo-500"
          />
          <button
            onClick={() => setConfirm(true)}
            disabled={!newPath}
            className="px-4 py-2 bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 rounded text-sm text-white"
          >
            Swap
          </button>
        </div>
        {swapMsg && <p className="text-xs text-green-400">{swapMsg}</p>}
      </div>

      {/* Swap history */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 overflow-hidden">
        <div className="px-4 py-3 border-b border-gray-800 text-xs text-gray-500">
          Swap History (last 20)
        </div>
        <table className="w-full text-xs">
          <thead>
            <tr className="border-b border-gray-800 text-gray-500">
              <th className="px-4 py-2 text-left">Time</th>
              <th className="px-4 py-2 text-left">Actor</th>
              <th className="px-4 py-2 text-left">Result</th>
            </tr>
          </thead>
          <tbody>
            {swaps.length === 0 && (
              <tr>
                <td colSpan={3} className="px-4 py-4 text-center text-gray-600">
                  No swaps recorded
                </td>
              </tr>
            )}
            {swaps.map((e, i) => (
              <tr key={i} className="border-b border-gray-800/50">
                <td className="px-4 py-2 text-gray-400">{e.timestamp}</td>
                <td className="px-4 py-2">{e.actor}</td>
                <td className="px-4 py-2 text-green-400">{e.result}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* Confirm dialog */}
      {confirm && (
        <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
          <div className="bg-gray-900 rounded-xl border border-gray-700 p-6 w-80 space-y-4">
            <p className="text-sm">Swap pool to:</p>
            <p className="font-mono text-xs bg-gray-800 px-3 py-2 rounded break-all">
              {newPath}
            </p>
            <div className="flex gap-3 justify-end">
              <button
                onClick={() => setConfirm(false)}
                className="px-3 py-1.5 text-xs text-gray-400 hover:text-white"
              >
                Cancel
              </button>
              <button
                onClick={() => doSwap.mutate()}
                className="px-3 py-1.5 text-xs bg-indigo-600 hover:bg-indigo-500 rounded text-white"
              >
                Confirm
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
