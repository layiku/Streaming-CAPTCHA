import React from "react";
import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
import Layout from "./components/Layout";
import Login from "./pages/Login";
import Dashboard from "./pages/Dashboard";
import Sessions from "./pages/Sessions";
import Pool from "./pages/Pool";
import Config from "./pages/Config";
import AuditLog from "./pages/AuditLog";
import Admins from "./pages/Admins";

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route path="/console/login" element={<Login />} />
        <Route path="/console" element={<Layout />}>
          <Route index element={<Navigate to="/console/dashboard" replace />} />
          <Route path="dashboard" element={<Dashboard />} />
          <Route path="sessions" element={<Sessions />} />
          <Route path="pool" element={<Pool />} />
          <Route path="config" element={<Config />} />
          <Route path="audit" element={<AuditLog />} />
          <Route path="admins" element={<Admins />} />
        </Route>
        <Route path="*" element={<Navigate to="/console/dashboard" replace />} />
      </Routes>
    </BrowserRouter>
  );
}
