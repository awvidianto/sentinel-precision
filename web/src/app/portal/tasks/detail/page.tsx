"use client";

import * as React from "react";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import { ArrowLeftIcon, FileTextIcon, Loader2Icon } from "lucide-react";

import { Markdown } from "@/components/markdown";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { Task } from "@/lib/types";

// Read-only report view: the admin reads the Markdown as produced, no editing.
// `?id=` instead of a path param because the static export has no
// generateStaticParams for dynamic routes.
function PortalReportInner() {
  const search = useSearchParams();
  const taskId = search.get("id") ?? "";
  const [task, setTask] = React.useState<Task | null>(null);
  const [report, setReport] = React.useState("");
  const [loading, setLoading] = React.useState(true);

  React.useEffect(() => {
    if (!taskId) return;
    let alive = true;
    void Promise.all([api.task(taskId).catch(() => null), api.report(taskId).catch(() => "")])
      .then(([taskRow, text]) => {
        if (!alive) return;
        setTask(taskRow);
        setReport(typeof text === "string" ? text : "");
      })
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [taskId]);

  return (
    <div className="flex flex-col gap-4">
      <Button asChild variant="ghost" size="sm" className="w-fit gap-2">
        <Link href="/portal/tasks">
          <ArrowLeftIcon className="size-4" />
          {t("Back to tasks")}
        </Link>
      </Button>

      <div>
        <h1 className="font-medium text-xl">{task?.name || task?.description || t("Task")}</h1>
        <p className="text-muted-foreground text-sm">{task?.goal}</p>
      </div>

      {loading ? (
        <div className="flex items-center gap-2 text-muted-foreground text-sm">
          <Loader2Icon className="size-4 animate-spin" />
          {t("Loading…")}
        </div>
      ) : (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-sm">
              <FileTextIcon className="size-4" /> {t("Penetration test report (Markdown)")}
            </CardTitle>
          </CardHeader>
          <CardContent>
            {report ? (
              <div className="rounded-md border bg-muted/20 p-4">
                <Markdown text={report} />
              </div>
            ) : (
              <div className="rounded-md border border-dashed py-16 text-center text-muted-foreground text-sm">
                {t("No report yet")}
              </div>
            )}
          </CardContent>
        </Card>
      )}
    </div>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function PortalReportPage() {
  return (
    <React.Suspense fallback={null}>
      <PortalReportInner />
    </React.Suspense>
  );
}
