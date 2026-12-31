import React, { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { errorText, isApiError, useAuth } from "@hieunyit/webkit-core";
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  ConfirmDialog,
  ErrorState,
  LoadingState,
  useToast,
} from "@hieunyit/webkit-ui";
import {
  PLUGINS_KEY,
  pluginApi,
  type IntegrationPolicy,
  type IntegrationPolicyStatus,
} from "./api";

const INTEGRATIONS_KEY = [...PLUGINS_KEY, "integrations"] as const;

const STATUS_VARIANT = {
  approved: "success",
  pending: "warning",
  unapproved: "danger",
} as const;

/** Tóm tắt một chính sách: máy chủ:cổng, mạng nội bộ, HTTP, xác thực (tên biến, không bao giờ giá trị), giới hạn. */
function PolicySummary({ policy }: { policy: IntegrationPolicy }) {
  const { t } = useTranslation("core");
  const auth = policy.auth;
  const rows: [string, string][] = [
    [
      t("plugins.integrations.hosts"),
      policy.hosts.map((h) => `${h.host}:${h.ports.join(",")}`).join(" · "),
    ],
    [
      t("plugins.integrations.private"),
      policy.allow_private
        ? policy.allowed_cidrs.join(", ")
        : t("plugins.integrations.privateOff"),
    ],
    [
      t("plugins.integrations.http"),
      policy.allow_http
        ? t("plugins.integrations.httpOn")
        : t("plugins.integrations.httpOff"),
    ],
    [
      t("plugins.integrations.auth"),
      auth
        ? [auth.type, auth.secret_ref, auth.header, auth.username]
            .filter(Boolean)
            .join(" · ")
        : t("plugins.integrations.authNone"),
    ],
    [t("plugins.integrations.timeout"), `${policy.timeout_ms / 1000} s`],
    [t("plugins.integrations.maxResponse"), `${policy.max_response_mb} MB`],
  ];
  return (
    <dl className="grid grid-cols-1 gap-x-4 gap-y-1 sm:grid-cols-[minmax(8rem,auto)_minmax(0,1fr)] text-[length:var(--wk-text-sm)]">
      {rows.map(([k, v]) => (
        <React.Fragment key={k}>
          <dt className="mt-2 text-[var(--wk-muted-fg)] sm:mt-0">{k}</dt>
          <dd className="min-w-0 break-words font-mono text-[length:var(--wk-text-xs)]">
            {v}
          </dd>
        </React.Fragment>
      ))}
    </dl>
  );
}

function IntegrationCard({
  it,
  onApprove,
}: {
  it: IntegrationPolicyStatus;
  onApprove: (it: IntegrationPolicyStatus) => void;
}) {
  const { t } = useTranslation("core");
  return (
    <Card
      data-testid="wk-integration-policy"
      data-id={it.id}
      data-status={it.status}
    >
      <CardHeader bordered>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <span className="min-w-0 break-all font-mono">{it.id}</span>
          <Badge variant={STATUS_VARIANT[it.status]}>
            {t(`plugins.integrations.status.${it.status}`)}
          </Badge>
          {!it.is_configured && (
            <Badge>{t("plugins.integrations.notConfigured")}</Badge>
          )}
        </CardTitle>
        <CardDescription>
          {t("plugins.integrations.usedBy")}:{" "}
          {it.used_by.length
            ? it.used_by.join(", ")
            : t("plugins.integrations.noUsers")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {it.changes.length > 0 && (
          <div>
            <h3 className="mb-1 text-[length:var(--wk-text-sm)] font-semibold">
              {t("plugins.integrations.changes")}
            </h3>
            <ul
              className="space-y-0.5 font-mono text-[length:var(--wk-text-xs)]"
              data-testid="wk-integration-changes"
            >
              {it.changes.map((c) => (
                <li key={`${c.field}:${c.value}:${c.kind}`} data-kind={c.kind}>
                  <Badge
                    variant={c.kind === "widen" ? "warning" : "default"}
                    className="mr-2"
                  >
                    {t(`plugins.integrations.${c.kind}`)}
                  </Badge>
                  {t(`plugins.integrations.field.${c.field}`, {
                    defaultValue: c.field,
                  })}
                  : {c.value}
                </li>
              ))}
            </ul>
          </div>
        )}
        {it.policy && (
          <div>
            <h3 className="mb-1 text-[length:var(--wk-text-sm)] font-semibold">
              {t("plugins.integrations.current")}
            </h3>
            <PolicySummary policy={it.policy} />
          </div>
        )}
        <div>
          <h3 className="mb-1 text-[length:var(--wk-text-sm)] font-semibold">
            {t("plugins.integrations.effective")}
          </h3>
          {it.effective_policy ? (
            <PolicySummary policy={it.effective_policy} />
          ) : (
            <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
              {t("plugins.integrations.nothingEffective")}
            </p>
          )}
        </div>
        {it.is_configured && it.status !== "approved" && (
          <Button onClick={() => onApprove(it)}>
            {t("plugins.integrations.approve")}
          </Button>
        )}
      </CardContent>
    </Card>
  );
}

/**
 * System › Plugin: chính sách integration profile (A4). Ẩn khi không có profile nào; profile chờ duyệt hiện phần
 * thay đổi (widen chờ duyệt, narrow đã áp dụng) và nút duyệt (super admin, phiên nâng cấp, audit).
 */
export default function IntegrationPoliciesSection() {
  const { t } = useTranslation("core");
  const { api } = useAuth();
  const { toast } = useToast();
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: INTEGRATIONS_KEY,
    queryFn: () => pluginApi.integrations(api).then((r) => r.items),
  });
  // Bản chính sách (và policy_hash) người duyệt thấy lúc mở hộp: duyệt luôn gửi đúng hash này, không đọc lại từ query.
  const [target, setTarget] = useState<IntegrationPolicyStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const items = q.data ?? [];
  // Dữ liệu tải lại trong lúc hộp đang mở đổi hash: báo đã đổi và bắt mở lại, không duyệt hash chưa xem.
  const live = target ? items.find((it) => it.id === target.id) : undefined;
  const changed = !!target && !!live && live.policy_hash !== target.policy_hash;
  const close = () => {
    setTarget(null);
    setError(null);
  };
  const open = (it: IntegrationPolicyStatus) => {
    setError(null);
    setTarget(it);
  };
  if (q.isSuccess && items.length === 0) return null;
  const refresh = () =>
    void qc.invalidateQueries({ queryKey: INTEGRATIONS_KEY });
  const approve = async () => {
    if (!target) return;
    if (changed) {
      close();
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await pluginApi.approveIntegration(api, target);
      close();
      toast({ title: t("plugins.integrations.approved"), tone: "success" });
      refresh();
    } catch (err) {
      // 409: cấu hình vừa đổi (policy_hash khác) → tải lại để người duyệt xem chính sách mới.
      if (isApiError(err) && err.status === 409) {
        // Đóng hộp duyệt: người duyệt phải xem lại chính sách mới rồi mới duyệt lại (không gửi lại hash cũ).
        close();
        toast({ title: t("plugins.integrations.hashMismatch"), tone: "danger" });
        refresh();
      } else {
        setError(errorText(err));
      }
    } finally {
      setBusy(false);
    }
  };
  return (
    <section
      className="mt-6 space-y-3"
      aria-labelledby="wk-integration-policies-title"
      data-testid="wk-integration-policies"
    >
      <div>
        <h2
          id="wk-integration-policies-title"
          className="text-[length:var(--wk-text-lg)] font-semibold"
        >
          {t("plugins.integrations.title")}
        </h2>
        <p className="text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
          {t("plugins.integrations.desc")}
        </p>
      </div>
      {q.isLoading && <LoadingState rows={2} />}
      {q.isError && <ErrorState error={q.error} onRetry={() => void q.refetch()} />}
      {items.map((it) => (
        <IntegrationCard key={it.id} it={it} onApprove={open} />
      ))}
      <ConfirmDialog
        open={!!target}
        onClose={close}
        onConfirm={approve}
        danger={false}
        loading={busy}
        error={changed ? t("plugins.integrations.hashMismatch") : error}
        title={t("plugins.integrations.approveTitle", { id: target?.id ?? "" })}
        description={t("plugins.integrations.approveDesc")}
        confirmLabel={t("plugins.integrations.approve")}
      />
    </section>
  );
}
