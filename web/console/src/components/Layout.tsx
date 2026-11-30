import React, { useEffect } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import {
  LayoutDashboard,
  Users,
  Database,
  Settings,
  ScrollText,
  UserCog,
  LogOut,
  Wifi,
  WifiOff,
} from "lucide-react";
import { logout } from "../api";
import { useAppStore } from "../store";
import { startWS, stopWS } from "../ws";

const nav = [
  { to: "/console/dashboard", label: "Dashboard", icon: LayoutDashboard },
  { to: "/console/sessions", label: "Sessions", icon: Users },
  { to: "/console/pool", label: "Pool", icon: Database },
  { to: "/console/config", label: "Config", icon: Settings },
  { to: "/console/audit", label: "Audit Log", icon: ScrollText },
  { to: "/console/admins", label: "Admins", icon: UserCog },
];

export default function Layout() {
  const navigate = useNavigate();
  const { auth, wsConnected } = useAppStore();

  useEffect(() => {
    if (!auth) {
      navigate("/console/login", { replace: true });
      return;
    }
    startWS();
    return () => stopWS();
  }, [auth, navigate]);

  if (!auth) return null;

  const handleLogout = async () => {
    await logout().catch(() => {});
    useAppStore.getState().setAuth(null);
    navigate("/console/login", { replace: true });
  };

  return (
    <div className="flex h-screen bg-gray-950">
      {/* Sidebar */}
      <aside className="w-56 bg-gray-900 border-r border-gray-800 flex flex-col">
        <div className="px-4 py-5 border-b border-gray-800">
          <h1 className="text-sm font-bold text-indigo-400 tracking-widest uppercase">
            LSDC Console
          </h1>
        </div>
        <nav className="flex-1 py-4 space-y-1 px-2">
          {nav.map(({ to, label, icon: Icon }) => (
            <NavLink
              key={to}
              to={to}
              className={({ isActive }) =>
                `flex items-center gap-3 px-3 py-2 rounded-md text-sm transition-colors ${
                  isActive
                    ? "bg-indigo-600 text-white"
                    : "text-gray-400 hover:bg-gray-800 hover:text-white"
                }`
              }
            >
              <Icon size={16} />
              {label}
            </NavLink>
          ))}
        </nav>
        <div className="p-4 border-t border-gray-800 space-y-3">
          <div className="flex items-center gap-2 text-xs text-gray-500">
            {wsConnected ? (
              <Wifi size={12} className="text-green-400" />
            ) : (
              <WifiOff size={12} className="text-red-400" />
            )}
            {wsConnected ? "Live" : "Reconnecting…"}
          </div>
          <div className="text-xs text-gray-500">{auth.username}</div>
          <button
            onClick={handleLogout}
            className="flex items-center gap-2 text-xs text-gray-400 hover:text-red-400 transition-colors"
          >
            <LogOut size={12} /> Logout
          </button>
        </div>
      </aside>

      {/* Main */}
      <main className="flex-1 overflow-y-auto p-6">
        <Outlet />
      </main>
    </div>
  );
}
