"use client";

import * as React from "react";

import { Loader2Icon } from "lucide-react";

import { Card, CardContent } from "@/components/ui/card";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { Company } from "@/lib/types";

// Read-only for now: hosts, profile fields and the monthly host quota land in the
// next phase, together with the create/edit forms.
export default function PortalCompaniesPage() {
  const [companies, setCompanies] = React.useState<Company[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    let alive = true;
    api
      .companies()
      .then((rows) => alive && setCompanies(rows))
      .catch(() => alive && setError(t("Unable to load companies")))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, []);

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="font-medium text-xl">{t("Companies")}</h1>
        <p className="text-muted-foreground text-sm">{t("Clients under testing.")}</p>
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
                <div key={company.id} className="flex items-center justify-between gap-4 py-3 text-sm">
                  <span className="truncate">{company.name}</span>
                  <span className="text-muted-foreground tabular-nums">
                    {t("{count} assets", { count: company.asset_count })}
                  </span>
                </div>
              ))
            )}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
