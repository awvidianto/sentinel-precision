"use client";

import * as React from "react";

import Link from "next/link";

import { ChevronRightIcon, Loader2Icon, PlusIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { PortalCompany } from "@/lib/types";

export default function PortalCompaniesPage() {
  const [companies, setCompanies] = React.useState<PortalCompany[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");
  const [open, setOpen] = React.useState(false);
  const [name, setName] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const load = React.useCallback(() => {
    setLoading(true);
    api
      .portalCompanies()
      .then((res) => {
        setCompanies(res.companies);
        setError("");
      })
      .catch(() => setError(t("Unable to load companies")))
      .finally(() => setLoading(false));
  }, []);

  React.useEffect(load, [load]);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      await api.createCompany(name, []);
      toast.success(t("Company created"));
      setOpen(false);
      setName("");
      load();
    } catch {
      toast.error(t("Could not create the company (name already used?)"));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-medium text-xl">{t("Companies")}</h1>
          <p className="text-muted-foreground text-sm">
            {t("Clients under testing. Each company keeps at most 5 active hosts per month.")}
          </p>
        </div>
        <Button size="sm" className="gap-2" onClick={() => setOpen(true)}>
          <PlusIcon className="size-4" /> {t("New company")}
        </Button>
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
            {companies.length === 0 ? (
              <p className="py-6 text-center text-muted-foreground text-sm">{t("No companies yet")}</p>
            ) : (
              companies.map((company) => (
                <Link
                  key={company.id}
                  href={`/portal/companies/detail?id=${company.id}`}
                  className="flex items-center justify-between gap-4 py-3 text-sm hover:opacity-80"
                >
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate font-medium">{company.name}</span>
                    <span className="truncate text-muted-foreground text-xs">
                      {[company.industry, company.region, company.scale].filter(Boolean).join(" · ") ||
                        t("Profile not filled in")}
                    </span>
                  </span>
                  <span className="flex shrink-0 items-center gap-2">
                    <Badge variant={company.hosts_active >= 5 ? "secondary" : "outline"}>
                      {t("{count}/5 hosts", { count: company.hosts_active })}
                    </Badge>
                    <ChevronRightIcon className="size-4 text-muted-foreground" />
                  </span>
                </Link>
              ))
            )}
          </CardContent>
        </Card>
      )}

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("New client company")}</DialogTitle>
            <DialogDescription>{t("Company name as written on the authorization letter.")}</DialogDescription>
          </DialogHeader>
          <form onSubmit={create} className="flex flex-col gap-3">
            <div className="space-y-1.5">
              <Label htmlFor="company-name">{t("Company name")}</Label>
              <Input id="company-name" value={name} onChange={(e) => setName(e.target.value)} required />
            </div>
            <DialogFooter>
              <Button type="submit" size="sm" disabled={busy}>
                {busy ? t("Saving…") : t("Create")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
