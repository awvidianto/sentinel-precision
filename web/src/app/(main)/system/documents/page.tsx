"use client";

import * as React from "react";

import { CheckIcon, DownloadIcon, FileTextIcon, Loader2Icon, XIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { CompanyDocument } from "@/lib/types";

// Operator review queue for uploaded preparation documents. The decision is
// advisory evidence for the approval gate; it never blocks a run by itself.
export default function DocumentsReviewPage() {
  const [documents, setDocuments] = React.useState<CompanyDocument[]>([]);
  const [companyNames, setCompanyNames] = React.useState<Record<number, string>>({});
  const [loading, setLoading] = React.useState(true);
  const [notes, setNotes] = React.useState<Record<number, string>>({});

  const load = React.useCallback(() => {
    setLoading(true);
    api
      .companies()
      .then(async (companies) => {
        const names: Record<number, string> = {};
        for (const c of companies) names[c.id] = c.name;
        setCompanyNames(names);
        const all: CompanyDocument[] = [];
        for (const company of companies) {
          try {
            const res = await api.companyDocuments(company.id);
            all.push(...res.documents);
          } catch {
            // A company in the middle of being marked/unmarked can 404; skip it.
          }
        }
        all.sort((a, b) => (a.status === "pending" ? 0 : 1) - (b.status === "pending" ? 0 : 1));
        setDocuments(all);
      })
      .catch(() => toast.error(t("Unable to load documents")))
      .finally(() => setLoading(false));
  }, []);

  React.useEffect(load, [load]);

  async function decide(doc: CompanyDocument, status: "approved" | "rejected") {
    try {
      await api.reviewDocument(doc.id, status, notes[doc.id] ?? "");
      toast.success(status === "approved" ? t("Document approved") : t("Document rejected"));
      load();
    } catch {
      toast.error(t("Could not save the decision"));
    }
  }

  return (
    <div className="flex flex-col gap-6 p-4 lg:p-6">
      <div>
        <h1 className="flex items-center gap-2 font-medium text-xl">
          <FileTextIcon className="size-5" /> {t("Client documents")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t("Authorization letters, NDAs and SoWs uploaded by the portal. Review before approving the matching task.")}
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">{t("Queue")}</CardTitle>
          <CardDescription>{t("Pending items first.")}</CardDescription>
        </CardHeader>
        <CardContent className="divide-y">
          {loading ? (
            <div className="flex items-center gap-2 py-4 text-muted-foreground text-sm">
              <Loader2Icon className="size-4 animate-spin" />
              {t("Loading…")}
            </div>
          ) : documents.length === 0 ? (
            <p className="py-6 text-center text-muted-foreground text-sm">{t("No documents uploaded")}</p>
          ) : (
            documents.map((doc) => (
              <div key={doc.id} className="flex flex-col gap-2 py-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate text-sm">
                      {companyNames[doc.company_id] ?? `#${doc.company_id}`} · {doc.filename}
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
                      {doc.uploaded_by}
                    </span>
                  </span>
                  <span className="flex items-center gap-2">
                    <Badge
                      variant={
                        doc.status === "approved" ? "outline" : doc.status === "rejected" ? "destructive" : "secondary"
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
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    className="h-8 max-w-sm"
                    placeholder={t("Review note (optional)")}
                    value={notes[doc.id] ?? ""}
                    onChange={(e) => setNotes((prev) => ({ ...prev, [doc.id]: e.target.value }))}
                  />
                  <Button size="sm" variant="outline" className="gap-2" onClick={() => decide(doc, "approved")}>
                    <CheckIcon className="size-4" /> {t("Approve")}
                  </Button>
                  <Button size="sm" variant="ghost" className="gap-2" onClick={() => decide(doc, "rejected")}>
                    <XIcon className="size-4" /> {t("Reject")}
                  </Button>
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>
    </div>
  );
}
