import { useMemo } from "react";

interface TopOffendersProps {
  title: string;
  processes: Array<{ pid: number; name: string; cpu: number; memory: number }>;
  sortKey: "cpu" | "memory";
  color: string;
  format: (v: number) => string;
}

export default function TopOffenders({
  title,
  processes,
  sortKey,
  color,
  format,
}: TopOffendersProps) {
  const top5 = useMemo(() => {
    // aggregate by name, processes with multiple processes shows as one entry
    const grouped = new Map<
      string,
      { name: string; value: number; count: number }
    >();

    for (const p of processes) {
      const existing = grouped.get(p.name);
      if (existing) {
        existing.value += p[sortKey];
        existing.count += 1;
      } else {
        grouped.set(p.name, { name: p.name, value: p[sortKey], count: 1 });
      }
    }

    return [...grouped.values()].sort((a, b) => b.value - a.value).slice(0, 5);
  }, [processes, sortKey]);

  const max = top5[0]?.value ?? 1;

  return (
    <div className="rounded-xl border border-(--border) bg-(--card) p-5 space-y-4">
      <p className="font-mono text-[10px] uppercase tracking-widest text-(--muted-foreground)">
        {title}
      </p>
      <div className="space-y-3">
        {top5.map((p) => (
          <div key={p.name} className="space-y-1">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 min-w-0">
                <span className="font-mono text-xs text-foreground truncate">
                  {p.name}
                </span>
                {p.count > 1 && (
                  <span className="shrink-0 font-mono text-[10px] text-(--muted-foreground) bg-(--muted) rounded px-1">
                    ×{p.count}
                  </span>
                )}
              </div>
              <span
                className="shrink-0 font-mono text-xs font-medium"
                style={{ color }}>
                {format(p.value)}
              </span>
            </div>
            <div className="h-1 w-full rounded-full bg-(--muted) overflow-hidden">
              <div
                className="h-full rounded-full transition-all duration-500"
                style={{
                  width: `${(p.value / max) * 100}%`,
                  background: color,
                }}
              />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
