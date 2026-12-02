"use client";

import * as React from "react";

import { CheckIcon, ClockIcon, FileCodeIcon, Loader2Icon, XIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { CompanyHost, LLMProfile, PortalCompany, PortalTaskRow, PromptTemplate } from "@/lib/types";

// Operator console for the portal: the approval queue, the prompt template, the
// prompt model and the weekly windows. Everything the admin must not touch.
export default function PortalReviewPage() {
  const [tasks, setTasks] = React.useState<PortalTaskRow[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [reasons, setReasons] = React.useState<Record<string, string>>({});
  const [snapshot, setSnapshot] = React.useState<PortalTaskRow | null>(null);

  const [companies, setCompanies] = React.useState<PortalCompany[]>([]);
  const [hosts, setHosts] = React.useState<CompanyHost[]>([]);
  const [selectedCompany, setSelectedCompany] = React.useState("");

  const [templates, setTemplates] = React.useState<PromptTemplate[]>([]);
  const [body, setBody] = React.useState("");
  const [profiles, setProfiles] = React.useState<LLMProfile[]>([]);
  const [profileId, setProfileId] = React.useState("0");

  const load = React.useCallback(() => {
    setLoading(true);
    api
      .portalTasks()
      .then(setTasks)
      .catch(() => toast.error(t("Unable to load the approval queue")))
      .finally(() => setLoading(false));
  }, []);

  React.useEffect(load, [load]);

  React.useEffect(() => {
    api
      .portalCompanies()
      .then((r) => setCompanies(r.companies))
      .catch(() => undefined);
    api
      .promptTemplates()
      .then((r) => {
        setTemplates(r.templates);
        const active = r.templates.find((x) => x.active);
        if (active) setBody(active.body);
      })
      .catch(() => undefined);
    api
      .llmProfiles()
      .then((rows) => setProfiles(rows))
      .catch(() => undefined);
    api
      .portalSettings()
      .then((s) => setProfileId(String(s.prompt_profile_id)))
      .catch(() => undefined);
  }, []);

  React.useEffect(() => {
    if (!selectedCompany) return;
    api
      .companyHosts(Number(selectedCompany))
      .then((r) => setHosts(r.hosts.filter((h) => h.status === "active")))
      .catch(() => setHosts([]));
  }, [selectedCompany]);

  const pending = tasks.filter((task) => task.approval_status === "pending");

  async function decide(task: PortalTaskRow, decision: "approve" | "reject") {
    try {
      await api.decideTask(task.id, decision, reasons[task.id] ?? "");
      toast.success(decision === "approve" ? t("Task approved") : t("Task rejected"));
      load();
    } catch {
      toast.error(t("Could not save the decision"));
    }
  }

  async function approveAll() {
    const companyIds = [...new Set(pending.map((task) => task.company_name))];
    let total = 0;
    for (const name of companyIds) {
      const company = companies.find((c) => c.name === name);
      if (!company) continue;
      try {
        const res = await api.approveCompanyTasks(company.id);
        total += res.approved;
      } catch {
        // Keep going: one company failing must not stop the rest.
      }
    }
    toast.success(t("{count} task(s) approved", { count: total }));
    load();
  }

  async function saveTemplate() {
    try {
      await api.createPromptTemplate({ nkey: "pentest-web-host", engagement: "webapp", body });
      toast.success(t("New template version activated"));
      const r = await api.promptTemplates();
      setTemplates(r.templates);
    } catch (e) {
      toast.error((e as Error).message);
    }
  }

  async function saveProfile(id: string) {
    setProfileId(id);
    try {
      await api.setPortalSettings(Number(id));
      toast.success(t("Prompt model saved"));
    } catch {
      toast.error(t("Could not save the prompt model"));
    }
  }

  async function saveSchedule(host: CompanyHost, weekday: string, start: string, end: string) {
    try {
      await api.setHostSchedule(host.id, { weekday: Number(weekday), window_start: start, window_end: end });
      toast.success(t("Schedule saved for {host}", { host: host.hostname }));
    } catch {
      toast.error(t("Invalid window (use HH:MM, start before end)"));
    }
  }

  return (
    <div className="flex flex-col gap-6 p-4 lg:p-6">
      <div>
        <h1 className="font-medium text-xl">{t("Portal review")}</h1>
        <p className="text-muted-foreground text-sm">
          {t("Drafts wait here for your decision. Nothing runs before it is approved.")}
        </p>
      </div>

      <Tabs defaultValue="queue">
        <TabsList>
          <TabsTrigger value="queue">{t("Queue ({count})", { count: pending.length })}</TabsTrigger>
          <TabsTrigger value="templates">{t("Template")}</TabsTrigger>
          <TabsTrigger value="schedules">{t("Weekly windows")}</TabsTrigger>
        </TabsList>

        <TabsContent value="queue" className="mt-4">
          <Card>
            <CardHeader className="flex-row items-center justify-between">
              <div>
                <CardTitle className="text-sm">{t("Pending")}</CardTitle>
                <CardDescription>{t("Open a task to read the rendered prompt before deciding.")}</CardDescription>
              </div>
              <Button size="sm" variant="outline" onClick={approveAll} disabled={pending.length === 0}>
                {t("Approve all pending")}
              </Button>
            </CardHeader>
            <CardContent className="divide-y">
              {loading ? (
                <div className="flex items-center gap-2 py-4 text-muted-foreground text-sm">
                  <Loader2Icon className="size-4 animate-spin" />
                  {t("Loading…")}
                </div>
              ) : tasks.length === 0 ? (
                <p className="py-6 text-center text-muted-foreground text-sm">{t("Queue is empty")}</p>
              ) : (
                tasks.map((task) => (
                  <div key={task.id} className="flex flex-col gap-2 py-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="flex min-w-0 flex-col">
                        <span className="truncate text-sm">{task.name}</span>
                        <span className="text-muted-foreground text-xs">
                          {task.company_name} · {task.hostname} · {task.created_by || "operator"}
                        </span>
                      </span>
                      <span className="flex items-center gap-2">
                        <Badge variant={task.approval_status === "approved" ? "outline" : "secondary"}>
                          {task.approval_status}
                        </Badge>
                        <Button size="sm" variant="ghost" className="gap-1" onClick={() => setSnapshot(task)}>
                          <FileCodeIcon className="size-4" /> {t("Prompt")}
                        </Button>
                      </span>
                    </div>
                    {task.approval_status === "pending" && (
                      <div className="flex flex-wrap items-center gap-2">
                        <Input
                          className="h-8 max-w-sm"
                          placeholder={t("Rejection reason (optional)")}
                          value={reasons[task.id] ?? ""}
                          onChange={(e) => setReasons((p) => ({ ...p, [task.id]: e.target.value }))}
                        />
                        <Button size="sm" className="gap-1" onClick={() => decide(task, "approve")}>
                          <CheckIcon className="size-4" /> {t("Approve")}
                        </Button>
                        <Button size="sm" variant="ghost" className="gap-1" onClick={() => decide(task, "reject")}>
                          <XIcon className="size-4" /> {t("Reject")}
                        </Button>
                      </div>
                    )}
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="templates" className="mt-4 flex flex-col gap-4">
          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Prompt model")}</CardTitle>
              <CardDescription>
                {t("Only writes the business-context sentence. Separate from the pentest execution profile.")}
              </CardDescription>
            </CardHeader>
            <CardContent>
              <Select value={profileId} onValueChange={saveProfile}>
                <SelectTrigger className="max-w-sm">
                  <SelectValue placeholder={t("Deterministic only")} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="0">{t("Deterministic only")}</SelectItem>
                  {profiles.map((p) => (
                    <SelectItem key={p.id} value={String(p.id)}>
                      {p.name} · {p.model}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Template body")}</CardTitle>
              <CardDescription>
                {t(
                  "Saving stores a new active version. Doctrine sections are copied verbatim; only placeholders are filled.",
                )}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <Textarea value={body} onChange={(e) => setBody(e.target.value)} className="min-h-96 font-mono text-xs" />
              <div className="flex items-center gap-2">
                <Button size="sm" onClick={saveTemplate}>
                  {t("Save as new version")}
                </Button>
                <span className="text-muted-foreground text-xs">
                  {t("Versions: {count}", { count: templates.length })}
                </span>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="schedules" className="mt-4">
          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Weekly windows")}</CardTitle>
              <CardDescription>
                {t("A draft is created inside the window, at most once per host per week.")}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <Select value={selectedCompany} onValueChange={setSelectedCompany}>
                <SelectTrigger className="max-w-sm">
                  <SelectValue placeholder={t("Pick a client")} />
                </SelectTrigger>
                <SelectContent>
                  {companies.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {hosts.map((host) => (
                <ScheduleRow key={host.id} host={host} onSave={saveSchedule} />
              ))}
              {selectedCompany && hosts.length === 0 && (
                <p className="text-muted-foreground text-sm">{t("This client has no active host")}</p>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      {snapshot && (
        <Card>
          <CardHeader className="flex-row items-center justify-between">
            <CardTitle className="text-sm">{t("Rendered prompt")}</CardTitle>
            <Button size="sm" variant="ghost" onClick={() => setSnapshot(null)}>
              {t("Close")}
            </Button>
          </CardHeader>
          <CardContent>
            <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-md border bg-muted/20 p-3 text-xs">
              {(snapshot as PortalTaskRow).prompt_snapshot || t("Open the task to load its prompt")}
            </pre>
          </CardContent>
        </Card>
      )}
    </div>
  );
}

function ScheduleRow({
  host,
  onSave,
}: {
  host: CompanyHost;
  onSave: (host: CompanyHost, weekday: string, start: string, end: string) => void;
}) {
  const [weekday, setWeekday] = React.useState("1");
  const [start, setStart] = React.useState("01:00");
  const [end, setEnd] = React.useState("05:00");

  React.useEffect(() => {
    api
      .hostSchedule(host.id)
      .then((r) => {
        setWeekday(String(r.schedule.weekday));
        setStart(r.schedule.window_start);
        setEnd(r.schedule.window_end);
      })
      .catch(() => undefined);
  }, [host.id]);

  return (
    <div className="flex flex-wrap items-end gap-2 border-b pb-3 text-sm last:border-0">
      <span className="min-w-40 font-mono">{host.hostname}</span>
      <div className="space-y-1">
        <Label className="text-xs">{t("Day")}</Label>
        <Select value={weekday} onValueChange={setWeekday}>
          <SelectTrigger className="h-8 w-24">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((d, i) => (
              <SelectItem key={d} value={String(i + 1)}>
                {d}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="space-y-1">
        <Label className="text-xs">{t("From")}</Label>
        <Input className="h-8 w-20" value={start} onChange={(e) => setStart(e.target.value)} />
      </div>
      <div className="space-y-1">
        <Label className="text-xs">{t("To")}</Label>
        <Input className="h-8 w-20" value={end} onChange={(e) => setEnd(e.target.value)} />
      </div>
      <Button size="sm" variant="outline" className="gap-1" onClick={() => onSave(host, weekday, start, end)}>
        <ClockIcon className="size-4" /> {t("Save")}
      </Button>
    </div>
  );
}
