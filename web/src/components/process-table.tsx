"use client";

import { useRef, useState, useMemo, useCallback, useEffect } from "react";
import {
  useReactTable,
  getCoreRowModel,
  getSortedRowModel,
  getFilteredRowModel,
  flexRender,
  createColumnHelper,
  SortingState,
} from "@tanstack/react-table";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  ArrowUpDown,
  ArrowUp,
  ArrowDown,
  Skull,
  AlertTriangle,
  ChevronRight,
  ChevronDown,
  GitBranch,
  List,
  Download,
} from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Badge } from "@/components/ui/badge";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { ProcessEntry, KillRequest, KillResponse } from "@/lib/types";
import {
  formatPercent,
  formatBytes,
  severityFromPercent,
  exportProcessesAsCSV,
} from "@/lib/utils";

interface ProcessTableProps {
  processes: ProcessEntry[];
  totalRam: number;
}

interface PendingKill {
  pid: number;
  name: string;
}

// FlatEntry extends ProcessEntry with tree metadata added by buildTree()
interface FlatEntry extends ProcessEntry {
  depth: number;
  hasChildren: boolean;
}

const columnHelper = createColumnHelper<FlatEntry>();

function SortIcon({ isSorted }: { isSorted: false | "asc" | "desc" }) {
  if (isSorted === "asc") return <ArrowUp className="ml-1 h-3 w-3 inline" />;
  if (isSorted === "desc") return <ArrowDown className="ml-1 h-3 w-3 inline" />;
  return <ArrowUpDown className="ml-1 h-3 w-3 inline opacity-30" />;
}

function severityClass(severity: "normal" | "warning" | "critical"): string {
  switch (severity) {
    case "warning":
      return "text-(--severity-warning)";
    case "critical":
      return "text-(--severity-critical)";
    default:
      return "text-foreground";
  }
}

// buildTree converts the flat process array into a depth-annotated flat array
// in tree order. Collapsed PIDs and their descendants are excluded.
function buildTree(
  processes: ProcessEntry[],
  sortKey: "cpu" | "memory",
  sortDesc: boolean,
  collapsed: Set<number>,
  userOnly: boolean,
): FlatEntry[] {
  // build children map
  const childrenMap = new Map<number, ProcessEntry[]>();
  const pidSet = new Set(processes.map((p) => p.pid));

  for (const p of processes) {
    // treat as root if ppid is 0 or parent doesn't exist in our list
    const parentKey = pidSet.has(p.ppid) ? p.ppid : 0;
    if (!childrenMap.has(parentKey)) childrenMap.set(parentKey, []);
    childrenMap.get(parentKey)!.push(p);
  }

  // sort children at each level
  const sortFn = (a: ProcessEntry, b: ProcessEntry) =>
    sortDesc ? b[sortKey] - a[sortKey] : a[sortKey] - b[sortKey];

  for (const [, children] of childrenMap) {
    children.sort(sortFn);
  }

  const result: FlatEntry[] = [];

  function walk(pid: number, depth: number) {
    const children = childrenMap.get(pid) ?? [];
    for (const p of children) {
      if (userOnly && !p.canKill) continue;
      const kids = childrenMap.get(p.pid) ?? [];
      const hasChildren = kids.length > 0;
      result.push({ ...p, depth, hasChildren });
      if (hasChildren && !collapsed.has(p.pid)) {
        walk(p.pid, depth + 1);
      }
    }
  }

  walk(0, 0);
  return result;
}

export function ProcessTable({ processes, totalRam }: ProcessTableProps) {
  const [sorting, setSorting] = useState<SortingState>([
    { id: "cpu", desc: true },
  ]);
  const [userOnly, setUserOnly] = useState(false);
  const [treeMode, setTreeMode] = useState(false);
  const [collapsed, setCollapsed] = useState<Set<number>>(new Set());
  const [killingPids, setKillingPids] = useState<Set<number>>(new Set());
  const [search, setSearch] = useState("");
  const [pendingKill, setPendingKill] = useState<PendingKill | null>(null);
  const parentRef = useRef<HTMLDivElement>(null);

  const toggleCollapse = useCallback((pid: number) => {
    setCollapsed((prev) => {
      const next = new Set(prev);
      if (next.has(pid)) {
        next.delete(pid);
      } else {
        next.add(pid);
      }
      return next;
    });
  }, []);

  const confirmKill = useCallback((pid: number, name: string) => {
    setPendingKill({ pid, name });
  }, []);

  const handleKill = useCallback(async () => {
    if (!pendingKill) return;
    const { pid, name } = pendingKill;
    setPendingKill(null);
    setKillingPids((prev) => new Set(prev).add(pid));

    try {
      const res = await fetch("/kill", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pid } satisfies KillRequest),
      });
      const result: KillResponse = await res.json();
      if (result.success) {
        toast.success(`${name} terminated`, {
          description: `PID ${pid} was killed successfully`,
        });
      } else {
        toast.error(`Failed to kill ${name}`, { description: result.error });
        setKillingPids((prev) => {
          const n = new Set(prev);
          n.delete(pid);
          return n;
        });
      }
    } catch {
      toast.error(`Failed to kill ${name}`, {
        description: "Network error — could not reach server",
      });
      setKillingPids((prev) => {
        const n = new Set(prev);
        n.delete(pid);
        return n;
      });
    }
  }, [pendingKill]);

  const sortKey = (sorting[0]?.id ?? "cpu") as "cpu" | "memory";
  const sortDesc = sorting[0]?.desc ?? true;

  // in tree mode we build the flat+depth array ourselves
  // in flat mode we let TanStack Table handle sorting/filtering normally
  const treeData = useMemo(() => {
    if (!treeMode || search) return null;
    return buildTree(processes, sortKey, sortDesc, collapsed, userOnly);
  }, [treeMode, search, processes, sortKey, sortDesc, collapsed, userOnly]);

  const columns = useMemo(
    () => [
      columnHelper.accessor("name", {
        header: "Process",
        cell: (info) => {
          const { depth, hasChildren, pid } = info.row.original;
          const isCollapsed = collapsed.has(pid);

          return (
            <div
              className="flex items-center gap-1 min-w-0"
              style={{ paddingLeft: treeMode && !search ? depth * 16 : 0 }}>
              {/* expand/collapse button */}
              {treeMode && !search && (
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    if (hasChildren) toggleCollapse(pid);
                  }}
                  className={`shrink-0 rounded p-0.5 transition-colors ${
                    hasChildren
                      ? "text-(--muted-foreground) hover:text-foreground hover:bg-(--muted)"
                      : "invisible"
                  }`}>
                  {hasChildren &&
                    (isCollapsed ? (
                      <ChevronRight className="h-3 w-3" />
                    ) : (
                      <ChevronDown className="h-3 w-3" />
                    ))}
                </button>
              )}
              {/* tree connector line for children */}
              {treeMode && !search && depth > 0 && (
                <span className="shrink-0 text-(--border) font-mono text-[10px] select-none">
                  └─
                </span>
              )}
              <span className="font-mono text-xs font-medium text-foreground truncate">
                {info.getValue()}
              </span>
            </div>
          );
        },
      }),
      columnHelper.accessor("pid", {
        header: "PID",
        cell: (info) => (
          <span className="font-mono text-xs text-(--muted-foreground)">
            {info.getValue()}
          </span>
        ),
      }),
      columnHelper.accessor("cpu", {
        header: "CPU",
        cell: (info) => {
          const value = info.getValue();
          const severity = severityFromPercent(value);
          return (
            <span
              className={`font-mono text-xs font-medium ${severityClass(severity)}`}>
              {formatPercent(value)}
            </span>
          );
        },
      }),
      columnHelper.accessor("memory", {
        header: "RAM",
        cell: (info) => {
          const value = info.getValue();
          const severity = severityFromPercent(value);
          const bytes = (value / 100) * totalRam;
          return (
            <div className="flex flex-col">
              <span
                className={`font-mono text-xs font-medium ${severityClass(severity)}`}>
                {formatPercent(value)}
              </span>
              <span className="font-mono text-[10px] text-(--muted-foreground)">
                {formatBytes(bytes)}
              </span>
            </div>
          );
        },
      }),
      columnHelper.accessor("owner", {
        header: "Owner",
        cell: (info) => (
          <Badge
            variant="outline"
            className="font-mono text-[10px] text-(--muted-foreground) border-(--border)">
            {info.getValue()}
          </Badge>
        ),
      }),
      columnHelper.accessor("canKill", {
        header: "",
        enableSorting: false,
        cell: (info) => {
          const pid = info.row.original.pid;
          const name = info.row.original.name;
          const canKill = info.getValue();
          const killing = killingPids.has(pid);

          return (
            <Button
              variant="ghost"
              size="sm"
              disabled={!canKill || killing}
              onClick={() => confirmKill(pid, name)}
              className={`h-7 px-2 font-mono text-xs transition-all ${
                killing
                  ? "text-(--severity-warning) opacity-60"
                  : canKill
                    ? "text-(--severity-critical) hover:bg-(--severity-critical)/10"
                    : "opacity-20 cursor-not-allowed"
              }`}>
              <Skull className="mr-1 h-3 w-3" />
              {killing ? "killing..." : "kill"}
            </Button>
          );
        },
      }),
    ],
    [
      killingPids,
      confirmKill,
      totalRam,
      treeMode,
      search,
      collapsed,
      toggleCollapse,
    ],
  );

  const flatData = useMemo(() => {
    if (treeData) return treeData;

    const currentPids = new Set(processes.map((p) => p.pid));
    setKillingPids((prev) => {
      const next = new Set([...prev].filter((pid) => currentPids.has(pid)));
      return next.size !== prev.size ? next : prev;
    });

    return processes
      .filter((p) => {
        if (userOnly && !p.canKill) return false;
        if (search) {
          const q = search.toLowerCase();
          return (
            p.name.toLowerCase().includes(q) || p.pid.toString().includes(q)
          );
        }
        return true;
      })
      .map((p) => ({ ...p, depth: 0, hasChildren: false }));
  }, [treeData, processes, userOnly, search]);

  const searchRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    function handleKeyDown(e: KeyboardEvent) {
      // ignore if user is already typing in an input
      if (
        e.target instanceof HTMLInputElement ||
        e.target instanceof HTMLTextAreaElement
      )
        return;
      if (e.key === "/") {
        e.preventDefault();
        searchRef.current?.focus();
      }
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, []);

  // eslint-disable-next-line react-hooks/incompatible-library
  const table = useReactTable({
    data: treeData ?? flatData,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: treeData ? getCoreRowModel() : getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    // disable tanstack sorting in tree mode — we sort manually in buildTree
    manualSorting: !!treeData,
  });

  const rows = table.getRowModel().rows;
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 48,
    overscan: 10,
  });
  const virtualItems = virtualizer.getVirtualItems();
  const totalVirtualSize = virtualizer.getTotalSize();

  return (
    <>
      {/* kill confirmation modal */}
      <Dialog open={!!pendingKill} onOpenChange={() => setPendingKill(null)}>
        <DialogContent className="bg-(--card) border-(--border) font-mono">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-foreground">
              <AlertTriangle className="h-4 w-4 text-(--severity-warning)" />
              confirm kill
            </DialogTitle>
            <DialogDescription className="text-(--muted-foreground) font-mono text-xs pt-2">
              you are about to terminate{" "}
              <span className="text-(--severity-critical) font-bold">
                {pendingKill?.name}
              </span>{" "}
              <span className="text-(--muted-foreground)">
                (PID {pendingKill?.pid})
              </span>
              <br className="my-1" />
              unsaved work in this process will be lost. this cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter className="gap-2 pt-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => setPendingKill(null)}
              className="font-mono text-xs border-(--border) text-(--muted-foreground) hover:text-foreground">
              cancel
            </Button>
            <Button
              size="sm"
              onClick={handleKill}
              className="font-mono text-xs bg-(--severity-critical) hover:bg-(--severity-critical)/80 text-white border-0">
              <Skull className="mr-1.5 h-3 w-3" />
              kill process
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <div className="rounded-xl border border-(--border) bg-(--card)">
        {/* toolbar */}
        <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 border-b border-(--border) px-4 py-3">
          <input
            ref={searchRef}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => e.key === "Escape" && setSearch("")}
            placeholder="search process or pid...  (/)"
            className="w-full sm:w-56 rounded-lg border border-(--border) bg-(--muted) px-3 py-1.5 font-mono text-xs text-foreground placeholder:text-(--muted-foreground) outline-none focus:border-(--accent) transition-colors"
          />
          <div className="flex items-center gap-3 flex-wrap">
            <button
              onClick={() => exportProcessesAsCSV(flatData, totalRam)}
              className="flex items-center gap-1.5 rounded-lg border border-(--border) px-3 py-1.5 font-mono text-xs text-(--muted-foreground) transition-all hover:text-foreground hover:border-(--muted-foreground)">
              <Download className="h-3 w-3" />
              <span className="hidden sm:inline">export</span>
            </button>
            <button
              onClick={() => setTreeMode((v) => !v)}
              className={`flex items-center gap-1.5 rounded-lg border px-3 py-1.5 font-mono text-xs transition-all ${
                treeMode
                  ? "border-(--accent) bg-(--accent)/10 text-(--accent)"
                  : "border-(--border) text-(--muted-foreground) hover:text-foreground hover:border-(--muted-foreground)"
              }`}>
              {treeMode ? (
                <GitBranch className="h-3 w-3" />
              ) : (
                <List className="h-3 w-3" />
              )}
              <span className="hidden sm:inline">
                {treeMode ? "tree" : "flat"}
              </span>
            </button>
            <div className="flex items-center gap-2">
              <span className="font-mono text-xs text-(--muted-foreground) hidden sm:inline">
                user tasks only
              </span>
              <span className="font-mono text-xs text-(--muted-foreground) sm:hidden">
                user only
              </span>
              <Switch
                checked={userOnly}
                onCheckedChange={setUserOnly}
                className="data-[state=checked]:bg-(--accent) data-[state=unchecked]:bg-(--muted-foreground)/30"
              />
            </div>
          </div>
        </div>

        {/* tree mode hint */}
        {treeMode && search && (
          <div className="border-b border-(--border) bg-(--muted)/40 px-4 py-2">
            <span className="font-mono text-[10px] text-(--muted-foreground)">
              tree view disabled while searching
            </span>
          </div>
        )}

        {/* header */}
        <div className="grid grid-cols-[2fr_1fr_1fr_80px] sm:grid-cols-[2fr_1fr_1fr_1fr_1fr_80px] border-b border-(--border) px-4">
          {table.getHeaderGroups().map((headerGroup) =>
            headerGroup.headers.map((header) => {
              const hiddenOnMobile = ["pid", "owner"].includes(header.id);
              return (
                <div
                  key={header.id}
                  onClick={
                    header.column.getCanSort()
                      ? header.column.getToggleSortingHandler()
                      : undefined
                  }
                  className={`py-2.5 font-mono text-[10px] uppercase tracking-widest text-(--muted-foreground) ${
                    hiddenOnMobile ? "hidden sm:block" : ""
                  } ${
                    header.column.getCanSort()
                      ? "cursor-pointer select-none hover:text-foreground transition-colors"
                      : ""
                  }`}>
                  {flexRender(
                    header.column.columnDef.header,
                    header.getContext(),
                  )}
                  {header.column.getCanSort() && (
                    <SortIcon isSorted={header.column.getIsSorted()} />
                  )}
                </div>
              );
            }),
          )}
        </div>

        {/* virtualised rows */}
        <div
          ref={parentRef}
          className="overflow-y-auto"
          style={{ height: 480 }}>
          <div style={{ height: totalVirtualSize, position: "relative" }}>
            {virtualItems.map((virtualItem) => {
              const row = rows[virtualItem.index];
              const killing = killingPids.has(row.original.pid);
              const isRoot =
                treeMode &&
                !search &&
                row.original.depth === 0 &&
                row.original.hasChildren;

              return (
                <div
                  key={row.id}
                  style={{
                    position: "absolute",
                    top: virtualItem.start,
                    left: 0,
                    right: 0,
                    height: virtualItem.size,
                  }}
                  className={`grid grid-cols-[2fr_1fr_1fr_80px] sm:grid-cols-[2fr_1fr_1fr_1fr_1fr_80px] items-center border-b px-4 transition-all ${
                    killing
                      ? "opacity-40 border-(--border)/50"
                      : isRoot
                        ? "bg-(--muted)/30 border-(--border)/70 hover:bg-(--muted)/50"
                        : "border-(--border)/50 hover:bg-(--muted)/50"
                  }`}>
                  {row.getVisibleCells().map((cell) => {
                    const hiddenOnMobile = ["pid", "owner"].includes(
                      cell.column.id,
                    );
                    return (
                      <div
                        key={cell.id}
                        className={hiddenOnMobile ? "hidden sm:block" : ""}>
                        {flexRender(
                          cell.column.columnDef.cell,
                          cell.getContext(),
                        )}
                      </div>
                    );
                  })}
                </div>
              );
            })}
          </div>
        </div>

        {/* footer */}
        <div className="flex items-center justify-between border-t border-(--border) px-4 py-2">
          <span className="font-mono text-[10px] text-(--muted-foreground)">
            {rows.length} processes
          </span>
          {treeMode && !search && (
            <button
              onClick={() => setCollapsed(new Set())}
              className="font-mono text-[10px] text-(--muted-foreground) hover:text-foreground transition-colors">
              expand all
            </button>
          )}
        </div>
      </div>
    </>
  );
}
