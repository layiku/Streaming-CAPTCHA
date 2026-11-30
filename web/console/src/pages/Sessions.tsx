import React, { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { getSessions, terminateSession, type SessionSnapshot } from "../api";
import { XCircle } from "lucide-react";

function ago(unix: number): string {
  const s = Math.floor(Date.now() / 1000 - unix);
  if (s < 60) return `${s}s ago`;
  return `${Math.floor(s / 60)}m ago`;
}

function DetailModal({
  session,
  onClose,
}: {
  session: SessionSnapshot;
  onClose: () => void;
}) {
  return (
    <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
      <div className="bg-gray-900 rounded-xl border border-gray-700 p-6 w-full max-w-md space-y-4">
        <div className="flex justify-between items-center">
          <h3 className="font-semibold text-sm">Session Detail</h3>
          <button onClick={onClose} className="text-gray-500 hover:text-white">
            ✕
          </button>
        </div>
        <dl className="space-y-2 text-sm">
          {[
            ["ID", session.id],
            ["IP", session.clientIP],
            ["State", session.state],
            ["Pool Epoch", session.poolEpoch],
            ["Created", new Date(session.createdAt * 1000).toISOString()],
            ["Expires", new Date(session.expiresAt * 1000).toISOString()],
          ].map(([k, v]) => (
            <div key={String(k)} className="flex gap-4">
              <dt className="text-gray-500 w-24 shrink-0">{k}</dt>
              <dd className="font-mono break-all">{String(v)}</dd>
            </div>
          ))}
        </dl>
        {/* Click map placeholder (320×240 grid) */}
        <div className="border border-gray-700 rounded aspect-[4/3] flex items-center justify-center text-xs text-gray-600">
          Click map — 320×240
        </div>
      </div>
    </div>
  );
}

export default function Sessions() {
  const qc = useQueryClient();
  const [selected, setSelected] = useState<SessionSnapshot | null>(null);
  const [confirmId, setConfirmId] = useState<string | null>(null);

  const { data, isLoading } = useQuery({
    queryKey: ["sessions"],
    queryFn: getSessions,
    refetchInterval: 3000,
  });

  const terminate = useMutation({
    mutationFn: terminateSession,
    onSuccess: () => {
      setConfirmId(null);
      qc.invalidateQueries({ queryKey: ["sessions"] });
    },
  });

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-semibold">Sessions</h2>
        <span className="text-xs text-gray-500">
          {data?.total ?? 0} active
        </span>
      </div>

      <div className="bg-gray-900 rounded-xl border border-gray-800 overflow-hidden">
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-gray-800 text-xs text-gray-500">
              <th className="px-4 py-2 text-left">ID</th>
              <th className="px-4 py-2 text-left">IP</th>
              <th className="px-4 py-2 text-left">Started</th>
              <th className="px-4 py-2 text-left">Epoch</th>
              <th className="px-4 py-2 text-left">State</th>
              <th className="px-4 py-2" />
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
            {data?.sessions.map((s) => (
              <tr
                key={s.id}
                className="border-b border-gray-800/50 hover:bg-gray-800/40 cursor-pointer"
                onClick={() => setSelected(s)}
              >
                <td className="px-4 py-2 font-mono text-xs text-gray-400">
                  {s.id.slice(0, 8)}…
                </td>
                <td className="px-4 py-2 text-gray-300">{s.clientIP}</td>
                <td className="px-4 py-2 text-gray-400">{ago(s.createdAt)}</td>
                <td className="px-4 py-2 text-gray-400">{s.poolEpoch}</td>
                <td className="px-4 py-2">
                  <span className="px-2 py-0.5 rounded-full text-xs bg-green-900/50 text-green-300">
                    {s.state}
                  </span>
                </td>
                <td
                  className="px-4 py-2 text-right"
                  onClick={(e) => e.stopPropagation()}
                >
                  <button
                    onClick={() => setConfirmId(s.id)}
                    className="text-red-500 hover:text-red-400"
                    title="Terminate"
                  >
                    <XCircle size={14} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* Confirm dialog */}
      {confirmId && (
        <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
          <div className="bg-gray-900 rounded-xl border border-gray-700 p-6 w-80 space-y-4">
            <p className="text-sm">Terminate session {confirmId.slice(0, 8)}…?</p>
            <div className="flex gap-3 justify-end">
              <button
                onClick={() => setConfirmId(null)}
                className="px-3 py-1.5 text-xs text-gray-400 hover:text-white"
              >
                Cancel
              </button>
              <button
                onClick={() => terminate.mutate(confirmId)}
                className="px-3 py-1.5 text-xs bg-red-600 hover:bg-red-500 rounded text-white"
              >
                Terminate
              </button>
            </div>
          </div>
        </div>
      )}

      {selected && (
        <DetailModal session={selected} onClose={() => setSelected(null)} />
      )}
    </div>
  );
}
