"use client";

import * as React from "react";

import Link from "next/link";

import { BuildingIcon, Loader2Icon, TargetIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { PortalCompany, Task } from "@/lib/types";

// Read-only overview: what the portal currently holds. Write actions arrive in
// the company/host and task phases.
export default function PortalOverviewPage() {
  const [companies, setCompanies] = React.useState<PortalCompany[]>([]);
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    let alive = true;
    Promise.all([api.portalCompanies(), api.tasks()])
      .then(([c, r]) => {
        if (!alive) return;
        setCompanies(c.companies);
        setTasks(r.tasks);
      })
      .catch(() => alive && setError(t("Unable to load the overview")))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, []);

  if (loading) {
    return (
      <div className="flex items-center gap-2 text-muted-foreground text-sm">
        <Loader2Icon className="size-4 animate-spin" />
        {t("Loading…")}
      </div>
    );
  }
  if (error) return <p className="text-destructive text-sm">{error}</p>;

  const recent = tasks.slice(0, 8);

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="font-medium text-xl">{t("Overview")}</h1>
        <p className="text-muted-foreground text-sm">{t("Client companies and their latest tasks.")}</p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <Card>
          <CardHeader className="flex-row items-center justify-between">
            <CardTitle className="text-sm">{t("Clients")}</CardTitle>
            <BuildingIcon className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent className="text-2xl font-medium tabular-nums">{companies.length}</CardContent>
        </Card>
        <Card>
          <CardHeader className="flex-row items-center justify-between">
            <CardTitle className="text-sm">{t("Tasks")}</CardTitle>
            <TargetIcon className="size-4 text-muted-foreground" />
          </CardHeader>
          <CardContent className="text-2xl font-medium tabular-nums">{tasks.length}</CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">{t("Latest tasks")}</CardTitle>
          <CardDescription>{t("Open a task to read its report.")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col divide-y">
          {recent.length === 0 ? (
            <p className="py-6 text-center text-muted-foreground text-sm">{t("No tasks yet")}</p>
          ) : (
            recent.map((task) => (
              <Link
                key={task.id}
                href={`/portal/tasks`}
                className="flex items-center justify-between gap-4 py-3 text-sm hover:opacity-80"
              >
                <span className="truncate">{task.name || task.description}</span>
                <Badge variant="secondary">{task.status}</Badge>
              </Link>
            ))
          )}
        </CardContent>
      </Card>
    </div>
  );
}
