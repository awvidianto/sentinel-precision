"use client";

import * as React from "react";

import Link from "next/link";

import { Loader2Icon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Card, CardContent } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { PortalTaskRow } from "@/lib/types";

export default function PortalTasksPage() {
  const [tasks, setTasks] = React.useState<PortalTaskRow[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    let alive = true;
    api
      .portalTasks()
      .then((rows) => alive && setTasks(rows))
      .catch(() => alive && setError(t("Unable to load tasks")))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, []);

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="font-medium text-xl">{t("Tasks")}</h1>
        <p className="text-muted-foreground text-sm">{t("One task per host per run. Reports open read-only.")}</p>
      </div>

      {loading ? (
        <div className="flex items-center gap-2 text-muted-foreground text-sm">
          <Loader2Icon className="size-4 animate-spin" />
          {t("Loading…")}
        </div>
      ) : error ? (
        <p className="text-destructive text-sm">{error}</p>
      ) : (
        <Card>
          <CardContent className="divide-y py-0">
            {tasks.length === 0 ? (
              <p className="py-6 text-center text-muted-foreground text-sm">{t("No tasks yet")}</p>
            ) : (
              tasks.map((task) => (
                <Link
                  key={task.id}
                  href={`/portal/tasks/detail?id=${task.id}`}
                  className="flex items-center justify-between gap-4 py-3 text-sm hover:opacity-80"
                >
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate">{task.name || task.hostname}</span>
                    <span className="truncate text-muted-foreground text-xs">
                      {task.company_name} · {task.hostname}
                      {task.approval_status === "rejected" && task.rejected_reason ? ` · ${task.rejected_reason}` : ""}
                    </span>
                  </span>
                  <span className="flex items-center gap-2">
                    <Badge variant={task.approval_status === "approved" ? "outline" : "secondary"}>
                      {task.approval_status}
                    </Badge>
                    <Badge variant="secondary">{task.status}</Badge>
                  </span>
                </Link>
              ))
            )}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
