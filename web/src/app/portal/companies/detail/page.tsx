"use client";

import * as React from "react";

import Link from "next/link";
import { useSearchParams } from "next/navigation";

import { ArrowLeftIcon, DownloadIcon, FileTextIcon, Loader2Icon, PlusIcon, Trash2Icon, UploadIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { CompanyDocument, CompanyHost, DocumentKind, FootprintAccount, HostRun, PortalCompany } from "@/lib/types";

// Host inventory for one client. Flat hostnames only: no wildcard, no scheme
// required (the API normalizes and rejects wildcards).
function PortalCompanyDetailInner() {
  const search = useSearchParams();
  const companyId = Number(search.get("id") ?? 0);

  const [company, setCompany] = React.useState<PortalCompany | null>(null);
  const [hosts, setHosts] = React.useState<CompanyHost[]>([]);
  const [used, setUsed] = React.useState(0);
  const [quota, setQuota] = React.useState(5);
  const [loading, setLoading] = React.useState(true);
  const [hostname, setHostname] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const [industry, setIndustry] = React.useState("");
  const [region, setRegion] = React.useState("");
  const [scale, setScale] = React.useState("");
  const [savingProfile, setSavingProfile] = React.useState(false);
  const [documents, setDocuments] = React.useState<CompanyDocument[]>([]);
  const [uploading, setUploading] = React.useState<DocumentKind | "">("");
  const [submitting, setSubmitting] = React.useState(0);
  const [history, setHistory] = React.useState<Record<number, HostRun[]>>({});
  const [accounts, setAccounts] = React.useState<FootprintAccount[]>([]);
  const fileInputs = React.useRef<Record<string, HTMLInputElement | null>>({});

  const load = React.useCallback(() => {
    if (!companyId) return;
    setLoading(true);
    Promise.all([
      api.portalCompanies(),
      api.companyHosts(companyId),
      api.companyDocuments(companyId),
      api.companyFootprint(companyId).catch(() => []),
    ])
      .then(([list, hostPage, docs, footprint]) => {
        setDocuments(docs.documents);
        setAccounts(footprint);
        for (const h of hostPage.hosts) {
          if (h.status === "active") {
            api
              .hostHistory(h.id)
              .then((res) => setHistory((prev) => ({ ...prev, [h.id]: res.runs })))
              .catch(() => undefined);
          }
        }
        const found = list.companies.find((c) => c.id === companyId) ?? null;
        setCompany(found);
        if (found) {
          setIndustry(found.industry);
          setRegion(found.region);
          setScale(found.scale);
        }
        setHosts(hostPage.hosts);
        setUsed(hostPage.used);
        setQuota(hostPage.quota);
      })
      .catch(() => toast.error(t("Unable to load the company")))
      .finally(() => setLoading(false));
  }, [companyId]);

  React.useEffect(load, [load]);

  async function addHost(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await api.createCompanyHost(companyId, hostname);
      setHostname("");
      if (res.over_quota) toast.warning(t("Host added, but this month is already above the quota"));
      else toast.success(t("Host added"));
      load();
    } catch {
      toast.error(t("Could not add the host (already active, or not a plain hostname)"));
    } finally {
      setBusy(false);
    }
  }

  async function retire(host: CompanyHost) {
    try {
      await api.retireHost(host.id);
      toast.success(t("Host retired"));
      load();
    } catch {
      toast.error(t("Could not retire the host"));
    }
  }

  async function submitTask(host: CompanyHost) {
    setSubmitting(host.id);
    try {
      await api.createPortalTask({ host_id: host.id });
      toast.success(t("Task submitted for approval"));
      load();
    } catch {
      toast.error(t("Could not submit (a live task may already exist for this host)"));
    } finally {
      setSubmitting(0);
    }
  }

  async function killAll() {
    try {
      const res = await api.killCompany(companyId);
      toast.success(t("{count} task(s) paused", { count: res.paused }));
      load();
    } catch {
      toast.error(t("Could not stop the tasks"));
    }
  }

  async function upload(kind: DocumentKind, file: File | null) {
    if (!file) return;
    setUploading(kind);
    try {
      await api.uploadCompanyDocument(companyId, kind, file);
      toast.success(t("Document uploaded"));
      load();
    } catch {
      toast.error(t("Upload failed (allowed: pdf, png, jpg, webp, txt, md, doc, docx up to 25 MiB)"));
    } finally {
      setUploading("");
      const input = fileInputs.current[kind];
      if (input) input.value = "";
    }
  }

  async function removeDocument(doc: CompanyDocument) {
    try {
      await api.deleteDocument(doc.id);
      toast.success(t("Document deleted"));
      load();
    } catch {
      toast.error(t("Could not delete the document"));
    }
  }

  async function saveProfile(e: React.FormEvent) {
    e.preventDefault();
    setSavingProfile(true);
    try {
      await api.updateCompanyProfile(companyId, { industry, region, scale });
      toast.success(t("Profile saved"));
      load();
    } catch {
      toast.error(t("Could not save the profile"));
    } finally {
      setSavingProfile(false);
    }
  }

  const active = hosts.filter((h) => h.status === "active");
  const retired = hosts.filter((h) => h.status === "retired");

  return (
    <div className="flex flex-col gap-6">
      <Button asChild variant="ghost" size="sm" className="w-fit gap-2">
        <Link href="/portal/companies">
          <ArrowLeftIcon className="size-4" />
          {t("Back to companies")}
        </Link>
      </Button>

      {loading ? (
        <div className="flex items-center gap-2 text-muted-foreground text-sm">
          <Loader2Icon className="size-4 animate-spin" />
          {t("Loading…")}
        </div>
      ) : (
        <>
          <div>
            <h1 className="font-medium text-xl">{company?.name ?? t("Company")}</h1>
            <div className="flex flex-wrap items-center gap-3">
              <p className="text-muted-foreground text-sm">
                {t("{used} of {quota} hosts added this month", { used, quota })}
              </p>
              <Button size="sm" variant="ghost" onClick={killAll}>
                {t("Stop all tasks")}
              </Button>
            </div>
          </div>

          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Client profile")}</CardTitle>
              <CardDescription>{t("Feeds the generated task prompt. Short answers are fine.")}</CardDescription>
            </CardHeader>
            <CardContent>
              <form onSubmit={saveProfile} className="grid gap-3 sm:grid-cols-3">
                <div className="space-y-1.5">
                  <Label htmlFor="industry">{t("Industry")}</Label>
                  <Input
                    id="industry"
                    value={industry}
                    onChange={(e) => setIndustry(e.target.value)}
                    placeholder="e-commerce"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="region">{t("Market / region")}</Label>
                  <Input
                    id="region"
                    value={region}
                    onChange={(e) => setRegion(e.target.value)}
                    placeholder="Indonesia"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="scale">{t("Scale")}</Label>
                  <Input
                    id="scale"
                    value={scale}
                    onChange={(e) => setScale(e.target.value)}
                    placeholder="100k+ users"
                  />
                </div>
                <Button type="submit" size="sm" className="w-fit" disabled={savingProfile}>
                  {savingProfile ? t("Saving…") : t("Save profile")}
                </Button>
              </form>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Test accounts found")}</CardTitle>
              <CardDescription>
                {t("Accounts used by past runs; hand these to the client for cleanup.")}
              </CardDescription>
            </CardHeader>
            <CardContent className="divide-y">
              {accounts.length === 0 ? (
                <p className="py-3 text-muted-foreground text-sm">{t("No account recorded yet")}</p>
              ) : (
                accounts.map((a) => (
                  <div
                    key={`${a.host}-${a.username}-${a.domain}`}
                    className="flex items-center justify-between py-2 text-sm"
                  >
                    <span className="truncate font-mono">
                      {a.username}@{a.domain}
                    </span>
                    <span className="text-muted-foreground text-xs">{a.host}</span>
                  </div>
                ))
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Foundation documents")}</CardTitle>
              <CardDescription>
                {t(
                  "Authorization letter, NDA and SoW. Uploads do not block a run; the operator rejects or approves them.",
                )}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              {(
                [
                  ["authorization_letter", "Authorization letter"],
                  ["nda", "NDA"],
                  ["sow", "Statement of Work"],
                ] as [DocumentKind, string][]
              ).map(([kind, label]) => (
                <div
                  key={kind}
                  className="flex flex-wrap items-center justify-between gap-2 border-b pb-2 last:border-0"
                >
                  <span className="text-sm">{t(label)}</span>
                  <div className="flex items-center gap-2">
                    <input
                      ref={(el) => {
                        fileInputs.current[kind] = el;
                      }}
                      type="file"
                      className="hidden"
                      accept=".pdf,.png,.jpg,.jpeg,.webp,.txt,.md,.doc,.docx"
                      onChange={(e) => upload(kind, e.target.files?.[0] ?? null)}
                    />
                    <Button
                      size="sm"
                      variant="outline"
                      className="gap-2"
                      disabled={uploading === kind}
                      onClick={() => fileInputs.current[kind]?.click()}
                    >
                      <UploadIcon className="size-4" />
                      {uploading === kind ? t("Uploading…") : t("Upload")}
                    </Button>
                  </div>
                </div>
              ))}

              <div className="divide-y">
                {documents.length === 0 ? (
                  <p className="py-4 text-muted-foreground text-sm">{t("No document uploaded")}</p>
                ) : (
                  documents.map((doc) => (
                    <div key={doc.id} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
                      <span className="flex min-w-0 flex-col">
                        <span className="flex items-center gap-2 truncate">
                          <FileTextIcon className="size-4 shrink-0 text-muted-foreground" />
                          {doc.filename}
                        </span>
                        <span className="text-muted-foreground text-xs">
                          {t(
                            doc.kind === "authorization_letter"
                              ? "Authorization letter"
                              : doc.kind === "nda"
                                ? "NDA"
                                : "Statement of Work",
                          )}
                          {" · "}
                          {new Date(doc.uploaded_at).toLocaleDateString()}
                          {doc.note ? ` · ${doc.note}` : ""}
                        </span>
                      </span>
                      <span className="flex items-center gap-2">
                        <Badge
                          variant={
                            doc.status === "approved"
                              ? "outline"
                              : doc.status === "rejected"
                                ? "destructive"
                                : "secondary"
                          }
                        >
                          {t(doc.status)}
                        </Badge>
                        <Button
                          size="icon"
                          variant="ghost"
                          title={t("Download")}
                          onClick={() =>
                            api.downloadDocument(doc.id, doc.filename).catch(() => toast.error(t("Download failed")))
                          }
                        >
                          <DownloadIcon className="size-4" />
                        </Button>
                        <Button size="icon" variant="ghost" title={t("Delete")} onClick={() => removeDocument(doc)}>
                          <Trash2Icon className="size-4" />
                        </Button>
                      </span>
                    </div>
                  ))
                )}
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-sm">{t("Hosts in scope")}</CardTitle>
              <CardDescription>{t("One host per task. Wildcards are not expanded.")}</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <form onSubmit={addHost} className="flex flex-wrap items-end gap-2">
                <div className="min-w-56 flex-1 space-y-1.5">
                  <Label htmlFor="hostname">{t("Hostname")}</Label>
                  <Input
                    id="hostname"
                    value={hostname}
                    onChange={(e) => setHostname(e.target.value)}
                    placeholder="app.contoh.co.id"
                    required
                  />
                </div>
                <Button type="submit" size="sm" className="gap-2" disabled={busy}>
                  <PlusIcon className="size-4" /> {t("Add host")}
                </Button>
              </form>

              <div className="divide-y">
                {active.length === 0 ? (
                  <p className="py-4 text-muted-foreground text-sm">{t("No active host")}</p>
                ) : (
                  active.map((host) => (
                    <div key={host.id} className="flex flex-col gap-2 py-2 text-sm">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="truncate font-mono">{host.hostname}</span>
                        <div className="flex items-center gap-2">
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={submitting === host.id}
                            onClick={() => submitTask(host)}
                          >
                            {submitting === host.id ? t("Submitting…") : t("Submit task")}
                          </Button>
                          <Button size="icon" variant="ghost" onClick={() => retire(host)} title={t("Retire")}>
                            <Trash2Icon className="size-4" />
                          </Button>
                        </div>
                      </div>
                      {(history[host.id] ?? []).length > 0 && (
                        <div className="flex flex-col gap-1 rounded-md border border-dashed p-2 text-xs">
                          {(history[host.id] ?? []).slice(0, 4).map((run) => (
                            <Link
                              key={run.id}
                              href={`/portal/tasks/detail?id=${run.id}`}
                              className="flex items-center justify-between"
                            >
                              <span>{new Date(run.created_at).toLocaleDateString()}</span>
                              <span className="text-muted-foreground">
                                {run.approval_status} · {t("{count} findings", { count: run.findings })}
                              </span>
                            </Link>
                          ))}
                        </div>
                      )}
                    </div>
                  ))
                )}
              </div>

              {retired.length > 0 && (
                <details className="text-sm">
                  <summary className="cursor-pointer text-muted-foreground">
                    {t("Retired hosts ({count})", { count: retired.length })}
                  </summary>
                  <div className="divide-y">
                    {retired.map((host) => (
                      <div key={host.id} className="flex items-center justify-between py-2">
                        <span className="truncate font-mono text-muted-foreground line-through">{host.hostname}</span>
                        <Badge variant="secondary">{host.month_key}</Badge>
                      </div>
                    ))}
                  </div>
                </details>
              )}
            </CardContent>
          </Card>
        </>
      )}
    </div>
  );
}

// useSearchParams must sit under a Suspense boundary for static export.
export default function PortalCompanyDetailPage() {
  return (
    <React.Suspense fallback={null}>
      <PortalCompanyDetailInner />
    </React.Suspense>
  );
}
