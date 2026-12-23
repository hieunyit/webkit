import React from "react";
import { describe, expect, it } from "vitest";
import "@testing-library/jest-dom/vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryHistory } from "@tanstack/react-router";
import { axe } from "vitest-axe";
import { createApiClient } from "@hieunyit/webkit-core";
import { createApp } from "./index";

// A4: System › Plugin hiện chính sách integration profile chờ duyệt (thay đổi widen/narrow, chính sách hiệu lực) và
// duyệt đúng policy_hash đang xem.

type Call = { method: string; path: string; body: any };

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: {
      "Content-Type":
        status >= 400 ? "application/problem+json" : "application/json",
    },
  });

const META = {
  version: "1",
  commit: "c",
  built_at: "2026-01-01T00:00:00Z",
  deploy_env: "prod",
  modules: [],
  features: {},
  locales: ["vi", "en"],
  import_kinds: [],
  export_kinds: [],
  enabled_plugins: [],
};

const policy = (hosts: string[]) => ({
  hosts: hosts.map((host) => ({ host, ports: [443] })),
  allow_private: true,
  allowed_cidrs: ["10.20.30.0/24"],
  allow_http: false,
  auth: { type: "bearer", secret_ref: "ERP_API_TOKEN" },
  timeout_ms: 10000,
  max_response_mb: 10,
});

const pending = {
  id: "company_erp",
  status: "pending",
  is_configured: true,
  policy: policy(["erp.company.internal", "hrm.company.internal"]),
  policy_hash: "sha256:" + "b".repeat(64),
  approved_policy: policy(["erp.company.internal"]),
  approved_policy_hash: "sha256:" + "a".repeat(64),
  effective_policy: policy(["erp.company.internal"]),
  changes: [{ field: "hosts", value: "hrm.company.internal", kind: "widen" }],
  used_by: ["erpsync"],
  approved_by: null,
  approved_at: "2026-12-01T00:00:00Z",
};

type Hooks = {
  list?: (n: number) => Response | undefined;
  approve?: (n: number, body: any) => Response | undefined;
};

function setup(hooks: Hooks = {}) {
  let listN = 0;
  let approveN = 0;
  const calls: Call[] = [];
  let approved = false;
  const fetchImpl = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), "http://t.local");
    const method = (init?.method ?? "GET").toUpperCase();
    const path = url.pathname.replace(/^\/api\/v1/, "");
    calls.push({
      method,
      path,
      body: typeof init?.body === "string" ? JSON.parse(init.body) : undefined,
    });
    if (path === "/integration-policies") {
      const over = hooks.list?.(listN++);
      if (over) return over;
    }
    if (path === "/integration-policies")
      return json({
        items: [
          approved ? { ...pending, status: "approved", changes: [] } : pending,
        ],
      });
    if (
      method === "POST" &&
      path === "/integration-policies/company_erp:approve"
    ) {
      const over = hooks.approve?.(approveN++, calls[calls.length - 1]!.body);
      if (over) return over;
      approved = true;
      return json({ ...pending, status: "approved", changes: [] });
    }
    if (path.endsWith("/notifications:count")) return json({ unread_count: 0 });
    if (path === "/meta") return json(META);
    if (method === "GET") return json({ items: [] });
    return json({}, 201);
  };
  const { App, queryClient } = createApp({
    modules: [],
    plugins: [],
    brand: { name: "T" },
    apiClient: createApiClient({ fetchImpl: fetchImpl as typeof fetch }),
    history: createMemoryHistory({
      initialEntries: ["/admin/system?tab=plugins"],
    }),
    initialAuth: {
      skipInitialFetch: true,
      session: { id: "s1", status: "active", csrf_token: "c" },
      user: {
        id: "u1",
        email: "a@x.io",
        name: "Alice",
        status: "active",
        created_at: "2026-01-01T00:00:00Z",
      },
      meta: META as never,
      permissions: ["system:manage"],
    },
  });
  const r = render(<App />);
  return { calls, container: r.container, queryClient };
}

describe("A4: chính sách tích hợp", () => {
  it("TestA4_IntegrationPolicyPendingAndApprove", async () => {
    const user = userEvent.setup();
    const { calls } = setup();
    const card = await screen.findByTestId("wk-integration-policy");
    expect(card).toHaveAttribute("data-status", "pending");
    expect(within(card).getByText("Chờ duyệt")).toBeInTheDocument();
    const changes = within(card).getByTestId("wk-integration-changes");
    expect(changes).toHaveTextContent("hrm.company.internal");
    expect(changes.querySelector('[data-kind="widen"]')).not.toBeNull();
    // credential: only the variable name is ever shown
    expect(card).toHaveTextContent("ERP_API_TOKEN");
    const r = await axe(screen.getByTestId("wk-integration-policies"), {
      rules: { "color-contrast": { enabled: false } },
    });
    expect(r.violations.map((v) => v.id)).toEqual([]);

    await user.click(
      within(card).getByRole("button", { name: "Duyệt chính sách" }),
    );
    await user.click(
      within(await screen.findByRole("dialog")).getByTestId(
        "wk-confirm-submit",
      ),
    );
    await waitFor(() =>
      expect(
        calls.some(
          (c) =>
            c.method === "POST" &&
            c.path === "/integration-policies/company_erp:approve",
        ),
      ).toBe(true),
    );
    const post = calls.find((c) => c.method === "POST")!;
    expect(post.body).toEqual({ policy_hash: pending.policy_hash });
    await waitFor(() =>
      expect(screen.getByTestId("wk-integration-policy")).toHaveAttribute(
        "data-status",
        "approved",
      ),
    );
  });

  it("shows an error with retry when the policy list fails instead of hiding the section", async () => {
    setup({ list: (n) => (n === 0 ? json({ title: "boom", status: 500, code: "internal" }, 500) : undefined) });
    const section = await screen.findByTestId("wk-integration-policies");
    expect(await within(section).findByRole("alert")).toBeInTheDocument();
  });

  it("after a 409 the stale target is dropped and a second approval sends the fresh hash", async () => {
    const user = userEvent.setup();
    const fresh = "sha256:" + "c".repeat(64);
    const { calls } = setup({
      list: (n) => (n >= 1 ? json({ items: [{ ...pending, policy_hash: fresh }] }) : undefined),
      approve: (n) => (n === 0 ? json({ title: "changed", status: 409, code: "conflict" }, 409) : undefined),
    });
    const card = await screen.findByTestId("wk-integration-policy");
    await user.click(within(card).getByRole("button", { name: "Duyệt chính sách" }));
    await user.click(within(await screen.findByRole("dialog")).getByTestId("wk-confirm-submit"));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await user.click(within(await screen.findByTestId("wk-integration-policy")).getByRole("button", { name: "Duyệt chính sách" }));
    await user.click(within(await screen.findByRole("dialog")).getByTestId("wk-confirm-submit"));
    await waitFor(() => expect(calls.filter((c) => c.method === "POST")).toHaveLength(2));
    const posts = calls.filter((c) => c.method === "POST");
    expect(posts[0]!.body).toEqual({ policy_hash: pending.policy_hash });
    expect(posts[1]!.body).toEqual({ policy_hash: fresh });
  });

  it("reopening the dialog after a failed approval does not show the previous error", async () => {
    const user = userEvent.setup();
    setup({ approve: (n) => (n === 0 ? json({ title: "nope", status: 500, code: "internal" }, 500) : undefined) });
    const card = await screen.findByTestId("wk-integration-policy");
    await user.click(within(card).getByRole("button", { name: "Duyệt chính sách" }));
    const dlg = await screen.findByRole("dialog");
    await user.click(within(dlg).getByTestId("wk-confirm-submit"));
    await waitFor(() => expect(within(dlg).getByRole("alert")).toBeInTheDocument());
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await user.click(within(screen.getByTestId("wk-integration-policy")).getByRole("button", { name: "Duyệt chính sách" }));
    expect(within(await screen.findByRole("dialog")).queryByRole("alert")).toBeNull();
  });
  it("a refetch while the dialog is open never approves a hash the reviewer did not see", async () => {
    const user = userEvent.setup();
    const fresh = "sha256:" + "d".repeat(64);
    const { calls, queryClient } = setup({
      list: (n) => (n >= 1 ? json({ items: [{ ...pending, policy_hash: fresh }] }) : undefined),
    });
    const card = await screen.findByTestId("wk-integration-policy");
    await user.click(within(card).getByRole("button", { name: "Duyệt chính sách" }));
    const dlg = await screen.findByRole("dialog");
    // The list refetches while the dialog is open and now carries a different policy_hash.
    await queryClient.invalidateQueries({ queryKey: ["admin", "plugins", "integrations"] });
    await waitFor(() => expect(within(dlg).getByRole("alert")).toBeInTheDocument());
    await user.click(within(dlg).getByTestId("wk-confirm-submit"));
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
  });
});
