import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";
import { ProcessEntry } from "@/lib/types";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function formatBytes(bytes: number): string {
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const exponent = Math.floor(Math.log(bytes) / Math.log(1024));
  const value = bytes / Math.pow(1024, exponent);
  return `${value.toFixed(1)} ${units[exponent]}`;
}

export function formatUptime(seconds: number): string {
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);

  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  return `${minutes}m`;
}

export function formatPercent(value: number): string {
  return `${Math.min(100, Math.max(0, value)).toFixed(2)}%`;
}

export function severityFromPercent(
  value: number,
): "normal" | "warning" | "critical" {
  if (value >= 90) return "critical";
  if (value >= 70) return "warning";
  return "normal";
}

export function exportProcessesAsCSV(
  processes: ProcessEntry[],
  totalRam: number,
): void {
  const headers = [
    "PID",
    "PPID",
    "Name",
    "CPU %",
    "RAM %",
    "RAM Used",
    "Owner",
    "Can Kill",
  ];

  const rows = processes.map((p) => [
    p.pid,
    p.ppid,
    // wrap name in quotes to handle process names with commas
    `"${p.name}"`,
    p.cpu.toFixed(2),
    p.memory.toFixed(2),
    formatBytes((p.memory / 100) * totalRam),
    p.owner,
    p.canKill ? "yes" : "no",
  ]);

  const csv = [headers, ...rows].map((row) => row.join(",")).join("\n");
  const blob = new Blob([csv], { type: "text/csv;charset=utf-8;" });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  const timestamp = new Date().toISOString().replace(/[:.]/g, "-").slice(0, 19);

  anchor.href = url;
  anchor.download = `procstream-${timestamp}.csv`;
  anchor.click();

  // revoke the object URL after the download is triggered to free memory
  URL.revokeObjectURL(url);
}
