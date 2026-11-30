import React, { useEffect, useState } from "react";
import { useQuery, useMutation } from "@tanstack/react-query";
import { getConfig, putConfig, type ConfigData } from "../api";

type EditableFields = Pick<
  ConfigData,
  "toleranceFrames" | "maxSessions" | "sessionTTL"
>;

export default function Config() {
  const { data: cfg, refetch } = useQuery({
    queryKey: ["config"],
    queryFn: getConfig,
  });

  const [form, setForm] = useState<EditableFields>({
    toleranceFrames: 2,
    maxSessions: 1000,
    sessionTTL: "30s",
  });
  const [diff, setDiff] = useState<Partial<EditableFields>>({});
  const [confirm, setConfirm] = useState(false);
  const [saved, setSaved] = useState("");

  useEffect(() => {
    if (cfg) {
      setForm({
        toleranceFrames: cfg.toleranceFrames,
        maxSessions: cfg.maxSessions,
        sessionTTL: cfg.sessionTTL,
      });
    }
  }, [cfg]);

  const save = useMutation({
    mutationFn: () => putConfig(diff),
    onSuccess: () => {
      setConfirm(false);
      setDiff({});
      setSaved("Saved.");
      refetch();
      setTimeout(() => setSaved(""), 3000);
    },
  });

  const handleChange = <K extends keyof EditableFields>(
    k: K,
    v: EditableFields[K]
  ) => {
    setForm((f) => ({ ...f, [k]: v }));
    if (cfg && v !== (cfg as unknown as EditableFields)[k]) {
      setDiff((d) => ({ ...d, [k]: v }));
    } else {
      setDiff((d) => {
        const copy = { ...d };
        delete copy[k];
        return copy;
      });
    }
  };

  return (
    <div className="space-y-6 max-w-lg">
      <h2 className="text-lg font-semibold">Config</h2>

      {/* Read-only fields */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 p-5 space-y-3">
        <h3 className="text-xs text-gray-500 uppercase tracking-wider">
          Read-only
        </h3>
        {[
          ["Listen Address", cfg?.addr],
          ["Pool Path", cfg?.poolPath],
          ["Dev Mode", cfg?.dev ? "true" : "false"],
        ].map(([k, v]) => (
          <div key={String(k)} className="flex justify-between text-sm">
            <span className="text-gray-500">{k}</span>
            <span className="font-mono">{String(v ?? "—")}</span>
          </div>
        ))}
      </div>

      {/* Editable fields */}
      <div className="bg-gray-900 rounded-xl border border-gray-800 p-5 space-y-4">
        <h3 className="text-xs text-gray-500 uppercase tracking-wider">
          Editable
        </h3>

        <div>
          <label className="block text-xs text-gray-400 mb-1">
            Tolerance Frames (0–10)
          </label>
          <input
            type="number"
            min={0}
            max={10}
            value={form.toleranceFrames}
            onChange={(e) =>
              handleChange("toleranceFrames", Number(e.target.value))
            }
            className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none focus:ring-2 focus:ring-indigo-500"
          />
        </div>

        <div>
          <label className="block text-xs text-gray-400 mb-1">
            Max Sessions
          </label>
          <input
            type="number"
            min={1}
            value={form.maxSessions}
            onChange={(e) =>
              handleChange("maxSessions", Number(e.target.value))
            }
            className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none focus:ring-2 focus:ring-indigo-500"
          />
        </div>

        <div>
          <label className="block text-xs text-gray-400 mb-1">
            Session TTL (e.g. 30s, 2m)
          </label>
          <input
            type="text"
            value={form.sessionTTL}
            onChange={(e) => handleChange("sessionTTL", e.target.value)}
            className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none focus:ring-2 focus:ring-indigo-500"
          />
        </div>

        {Object.keys(diff).length > 0 && (
          <div className="bg-gray-800 rounded p-3 text-xs space-y-1">
            <p className="text-gray-400">Pending changes:</p>
            {Object.entries(diff).map(([k, v]) => (
              <p key={k} className="text-yellow-300">
                {k}: {cfg ? String((cfg as unknown as Record<string,unknown>)[k]) : "?"} →{" "}
                {String(v)}
              </p>
            ))}
          </div>
        )}

        <button
          onClick={() => setConfirm(true)}
          disabled={Object.keys(diff).length === 0}
          className="px-4 py-2 bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 rounded text-sm text-white"
        >
          Save
        </button>
        {saved && <p className="text-xs text-green-400">{saved}</p>}
      </div>

      {confirm && (
        <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
          <div className="bg-gray-900 rounded-xl border border-gray-700 p-6 w-80 space-y-4">
            <p className="text-sm font-medium">Apply config changes?</p>
            <div className="text-xs space-y-1">
              {Object.entries(diff).map(([k, v]) => (
                <p key={k} className="text-yellow-300">
                  {k} → {String(v)}
                </p>
              ))}
            </div>
            <div className="flex gap-3 justify-end">
              <button
                onClick={() => setConfirm(false)}
                className="px-3 py-1.5 text-xs text-gray-400 hover:text-white"
              >
                Cancel
              </button>
              <button
                onClick={() => save.mutate()}
                className="px-3 py-1.5 text-xs bg-indigo-600 hover:bg-indigo-500 rounded text-white"
              >
                Apply
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
