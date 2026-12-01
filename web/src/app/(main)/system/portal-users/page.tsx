"use client";

import * as React from "react";

import { KeyRoundIcon, Loader2Icon, PlusIcon, Trash2Icon, UserCogIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import { Switch } from "@/components/ui/switch";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import type { PortalUser } from "@/lib/types";

// Operator-only screen: create the portal accounts that may only use /portal.
export default function PortalUsersPage() {
  const [users, setUsers] = React.useState<PortalUser[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [createOpen, setCreateOpen] = React.useState(false);
  const [username, setUsername] = React.useState("");
  const [password, setPassword] = React.useState("");
  const [busy, setBusy] = React.useState(false);
  const [resetFor, setResetFor] = React.useState<PortalUser | null>(null);
  const [newPassword, setNewPassword] = React.useState("");

  const load = React.useCallback(() => {
    setLoading(true);
    api
      .portalUsers()
      .then(setUsers)
      .catch(() => toast.error(t("Unable to load portal accounts")))
      .finally(() => setLoading(false));
  }, []);

  React.useEffect(load, [load]);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      await api.createPortalUser({ username, password, role: "admin" });
      toast.success(t("Portal account created"));
      setCreateOpen(false);
      setUsername("");
      setPassword("");
      load();
    } catch {
      toast.error(t("Could not create the account (username taken or too short?)"));
    } finally {
      setBusy(false);
    }
  }

  async function toggle(user: PortalUser, disabled: boolean) {
    try {
      await api.setPortalUserDisabled(user.id, disabled);
      load();
    } catch {
      toast.error(t("Could not update the account"));
    }
  }

  async function resetPassword(e: React.FormEvent) {
    e.preventDefault();
    if (!resetFor) return;
    setBusy(true);
    try {
      await api.setPortalUserPassword(resetFor.id, newPassword);
      toast.success(t("Password updated"));
      setResetFor(null);
      setNewPassword("");
    } catch {
      toast.error(t("Password change failed"));
    } finally {
      setBusy(false);
    }
  }

  async function remove(user: PortalUser) {
    try {
      await api.deletePortalUser(user.id);
      toast.success(t("Account deleted"));
      load();
    } catch {
      toast.error(t("Could not delete the account"));
    }
  }

  return (
    <div className="flex flex-col gap-6 p-4 lg:p-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 font-medium text-xl">
            <UserCogIcon className="size-5" /> {t("Portal accounts")}
          </h1>
          <p className="text-muted-foreground text-sm">
            {t("These accounts can only open /portal: clients, hosts, documents, and read-only reports.")}
          </p>
        </div>
        <Button size="sm" className="gap-2" onClick={() => setCreateOpen(true)}>
          <PlusIcon className="size-4" /> {t("New account")}
        </Button>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">{t("Accounts")}</CardTitle>
          <CardDescription>{t("Disable an account to end its access immediately.")}</CardDescription>
        </CardHeader>
        <CardContent className="divide-y">
          {loading ? (
            <div className="flex items-center gap-2 py-4 text-muted-foreground text-sm">
              <Loader2Icon className="size-4 animate-spin" />
              {t("Loading…")}
            </div>
          ) : users.length === 0 ? (
            <p className="py-6 text-center text-muted-foreground text-sm">{t("No portal accounts yet")}</p>
          ) : (
            users.map((user) => (
              <div key={user.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="flex min-w-0 flex-col">
                  <span className="flex items-center gap-2 text-sm">
                    {user.username}
                    <Badge variant={user.disabled ? "secondary" : "outline"}>
                      {user.disabled ? t("disabled") : t("active")}
                    </Badge>
                  </span>
                  <span className="text-muted-foreground text-xs">
                    {t("created by {who}", { who: user.created_by || "operator" })}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    className="gap-2"
                    onClick={() => {
                      setResetFor(user);
                      setNewPassword("");
                    }}
                  >
                    <KeyRoundIcon className="size-4" /> {t("Reset password")}
                  </Button>
                  <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    {t("enabled")}
                    <Switch checked={!user.disabled} onCheckedChange={(v) => toggle(user, !v)} />
                  </div>
                  <Button size="icon" variant="ghost" onClick={() => remove(user)} title={t("Delete")}>
                    <Trash2Icon className="size-4" />
                  </Button>
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("New portal account")}</DialogTitle>
            <DialogDescription>{t("At least 12 characters. Share it over a safe channel.")}</DialogDescription>
          </DialogHeader>
          <form onSubmit={create} className="flex flex-col gap-3">
            <div className="space-y-1.5">
              <Label htmlFor="new-username">{t("Username")}</Label>
              <Input
                id="new-username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="staf.ops"
                autoComplete="off"
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="new-password">{t("Password")}</Label>
              <Input
                id="new-password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                minLength={12}
                autoComplete="new-password"
                required
              />
            </div>
            <DialogFooter>
              <Button type="submit" size="sm" disabled={busy}>
                {busy ? t("Saving…") : t("Create")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog open={!!resetFor} onOpenChange={(v) => !v && setResetFor(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Reset password for {who}", { who: resetFor?.username ?? "" })}</DialogTitle>
            <DialogDescription>{t("This signs the account out of every session.")}</DialogDescription>
          </DialogHeader>
          <form onSubmit={resetPassword} className="flex flex-col gap-3">
            <div className="space-y-1.5">
              <Label htmlFor="reset-password">{t("New password")}</Label>
              <Input
                id="reset-password"
                type="password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                minLength={12}
                autoComplete="new-password"
                required
              />
            </div>
            <DialogFooter>
              <Button type="submit" size="sm" disabled={busy}>
                {busy ? t("Saving…") : t("Save")}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
