"use client";

import type { ReactNode } from "react";
import * as React from "react";

import Link from "next/link";
import { usePathname } from "next/navigation";

import { BuildingIcon, KeyRoundIcon, LayoutDashboardIcon, LogOutIcon, TargetIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { t } from "@/i18n";
import { auth } from "@/lib/auth";
import { cn } from "@/lib/utils";

// The portal is the restricted surface its non-technical staff may use. It shares
// the API and the auth cookie with the console, but has its own shell so the
// operator-only menus never appear (the server enforces the same split).
const nav = [
  { href: "/portal", label: "Overview", icon: LayoutDashboardIcon },
  { href: "/portal/companies", label: "Companies", icon: BuildingIcon },
  { href: "/portal/tasks", label: "Tasks", icon: TargetIcon },
  { href: "/portal/account", label: "My account", icon: KeyRoundIcon },
];

export default function PortalLayout({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const [ready, setReady] = React.useState(false);
  const [who, setWho] = React.useState("");

  React.useEffect(() => {
    const token = auth.getToken();
    if (!token) {
      auth.clearToken();
      window.location.href = "/login";
      return;
    }
    const user = auth.getCurrentUser();
    if (user && user.role !== "admin") {
      window.location.href = "/function/tasks";
      return;
    }
    setWho(user?.username ?? "");
    setReady(true);
  }, []);

  if (!ready) return null;

  function signOut() {
    auth.clearToken();
    window.location.href = "/login";
  }

  return (
    <div className="min-h-dvh bg-muted/30">
      <header className="border-b bg-background">
        <div className="mx-auto flex h-14 max-w-6xl items-center gap-6 px-4">
          <Link href="/portal" className="flex items-center gap-2 font-medium">
            <span className="text-sm">{t("Sentinel Precision Portal")}</span>
          </Link>
          <nav className="flex flex-1 items-center gap-1">
            {nav.map((item) => {
              const active = pathname === item.href;
              const Icon = item.icon;
              return (
                <Button
                  key={item.href}
                  asChild
                  variant={active ? "secondary" : "ghost"}
                  size="sm"
                  className={cn("gap-2", active && "font-medium")}
                >
                  <Link href={item.href}>
                    <Icon className="size-4" />
                    {t(item.label)}
                  </Link>
                </Button>
              );
            })}
          </nav>
          <span className="hidden text-muted-foreground text-sm sm:inline">{who}</span>
          <Button variant="ghost" size="sm" className="gap-2" onClick={signOut}>
            <LogOutIcon className="size-4" />
            {t("Sign out")}
          </Button>
        </div>
      </header>
      <main className="mx-auto max-w-6xl px-4 py-8">{children}</main>
    </div>
  );
}
