"use client";

import * as React from "react";

import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { auth } from "@/lib/auth";

export default function PortalAccountPage() {
  const [who, setWho] = React.useState("");
  const [oldPassword, setOldPassword] = React.useState("");
  const [newPassword, setNewPassword] = React.useState("");
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    setWho(auth.getCurrentUser()?.username ?? "");
  }, []);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    try {
      const res = await api.changePassword(oldPassword, newPassword);
      if (res.token) auth.setToken(res.token);
      setOldPassword("");
      setNewPassword("");
      toast.success(t("Password updated"));
    } catch {
      toast.error(t("Password change failed"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="flex max-w-lg flex-col gap-6">
      <div>
        <h1 className="font-medium text-xl">{t("My account")}</h1>
        <p className="text-muted-foreground text-sm">{who}</p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">{t("Change password")}</CardTitle>
          <CardDescription>{t("At least 12 characters.")}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="flex flex-col gap-3">
            <div className="space-y-1.5">
              <Label htmlFor="old">{t("Current password")}</Label>
              <Input
                id="old"
                type="password"
                value={oldPassword}
                onChange={(e) => setOldPassword(e.target.value)}
                autoComplete="current-password"
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="new">{t("New password")}</Label>
              <Input
                id="new"
                type="password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                autoComplete="new-password"
                minLength={12}
                required
              />
            </div>
            <Button type="submit" size="sm" disabled={saving} className="w-fit">
              {saving ? t("Saving…") : t("Save")}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
