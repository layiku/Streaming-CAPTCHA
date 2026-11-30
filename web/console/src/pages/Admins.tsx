import React, { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { getAdmins, createAdmin, disableAdmin, resetPassword } from "../api";
import { UserPlus } from "lucide-react";

export default function Admins() {
  const qc = useQueryClient();
  const [showCreate, setShowCreate] = useState(false);
  const [newUser, setNewUser] = useState({ username: "", password: "", role: "admin" });
  const [resetId, setResetId] = useState<string | null>(null);
  const [newPass, setNewPass] = useState("");
  const [msg, setMsg] = useState("");

  const { data } = useQuery({ queryKey: ["admins"], queryFn: getAdmins });

  const create = useMutation({
    mutationFn: () => createAdmin(newUser.username, newUser.password, newUser.role),
    onSuccess: () => {
      setShowCreate(false);
      setNewUser({ username: "", password: "", role: "admin" });
      setMsg("Admin created.");
      qc.invalidateQueries({ queryKey: ["admins"] });
      setTimeout(() => setMsg(""), 3000);
    },
    onError: (e: unknown) => setMsg((e as Error).message),
  });

  const disable = useMutation({
    mutationFn: disableAdmin,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admins"] }),
  });

  const reset = useMutation({
    mutationFn: () => resetPassword(resetId!, newPass),
    onSuccess: () => {
      setResetId(null);
      setNewPass("");
      setMsg("Password reset.");
      setTimeout(() => setMsg(""), 3000);
    },
  });

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-semibold">Admins</h2>
        <button
          onClick={() => setShowCreate(true)}
          className="flex items-center gap-2 px-3 py-1.5 bg-indigo-600 hover:bg-indigo-500 rounded text-xs text-white"
        >
          <UserPlus size={13} /> New Admin
        </button>
      </div>

      {msg && <p className="text-xs text-green-400">{msg}</p>}

      <div className="bg-gray-900 rounded-xl border border-gray-800 overflow-hidden">
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-gray-800 text-xs text-gray-500">
              <th className="px-4 py-2 text-left">Username</th>
              <th className="px-4 py-2 text-left">Role</th>
              <th className="px-4 py-2 text-left">Status</th>
              <th className="px-4 py-2 text-left">Created</th>
              <th className="px-4 py-2" />
            </tr>
          </thead>
          <tbody>
            {data?.admins.map((u) => (
              <tr key={u.id} className="border-b border-gray-800/50">
                <td className="px-4 py-2">{u.username}</td>
                <td className="px-4 py-2">
                  <span
                    className={`px-2 py-0.5 rounded-full text-xs ${
                      u.role === "superadmin"
                        ? "bg-purple-900/50 text-purple-300"
                        : "bg-blue-900/50 text-blue-300"
                    }`}
                  >
                    {u.role}
                  </span>
                </td>
                <td className="px-4 py-2">
                  <span
                    className={`text-xs ${
                      u.disabled
                        ? "text-red-400"
                        : u.locked
                          ? "text-yellow-400"
                          : "text-green-400"
                    }`}
                  >
                    {u.disabled ? "disabled" : u.locked ? "locked" : "active"}
                  </span>
                </td>
                <td className="px-4 py-2 text-xs text-gray-500">
                  {u.createdAt.slice(0, 10)}
                </td>
                <td className="px-4 py-2 text-right space-x-3">
                  <button
                    onClick={() => {
                      setResetId(u.id);
                      setNewPass("");
                    }}
                    className="text-xs text-indigo-400 hover:text-indigo-300"
                  >
                    Reset PW
                  </button>
                  {!u.disabled && (
                    <button
                      onClick={() => disable.mutate(u.id)}
                      className="text-xs text-red-400 hover:text-red-300"
                    >
                      Disable
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {/* Create admin modal */}
      {showCreate && (
        <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
          <div className="bg-gray-900 rounded-xl border border-gray-700 p-6 w-80 space-y-4">
            <h3 className="font-semibold text-sm">Create Admin</h3>
            <input
              placeholder="Username"
              value={newUser.username}
              onChange={(e) => setNewUser((u) => ({ ...u, username: e.target.value }))}
              className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none"
            />
            <input
              type="password"
              placeholder="Password"
              value={newUser.password}
              onChange={(e) => setNewUser((u) => ({ ...u, password: e.target.value }))}
              className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none"
            />
            <select
              value={newUser.role}
              onChange={(e) => setNewUser((u) => ({ ...u, role: e.target.value }))}
              className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none"
            >
              <option value="admin">admin</option>
              <option value="superadmin">superadmin</option>
            </select>
            <div className="flex gap-3 justify-end">
              <button
                onClick={() => setShowCreate(false)}
                className="px-3 py-1.5 text-xs text-gray-400 hover:text-white"
              >
                Cancel
              </button>
              <button
                onClick={() => create.mutate()}
                disabled={!newUser.username || !newUser.password}
                className="px-3 py-1.5 text-xs bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 rounded text-white"
              >
                Create
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Reset password modal */}
      {resetId && (
        <div className="fixed inset-0 bg-black/60 flex items-center justify-center z-50">
          <div className="bg-gray-900 rounded-xl border border-gray-700 p-6 w-80 space-y-4">
            <h3 className="font-semibold text-sm">Reset Password</h3>
            <input
              type="password"
              placeholder="New password"
              value={newPass}
              onChange={(e) => setNewPass(e.target.value)}
              className="w-full px-3 py-2 bg-gray-800 border border-gray-700 rounded text-sm text-white focus:outline-none"
            />
            <div className="flex gap-3 justify-end">
              <button
                onClick={() => setResetId(null)}
                className="px-3 py-1.5 text-xs text-gray-400 hover:text-white"
              >
                Cancel
              </button>
              <button
                onClick={() => reset.mutate()}
                disabled={!newPass}
                className="px-3 py-1.5 text-xs bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 rounded text-white"
              >
                Reset
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
