// Piclaw allowance response contract, adapted to Gi’s provider IDs.

export type AllowanceProvider = "anthropic" | "github-copilot" | "openai" | "openai-codex" | "opencode-go" | "radius" | "xai";

export interface AllowanceAccount {
  provider: AllowanceProvider;
  usage: SubscriptionUsage | null;
  stale: boolean;
  error: string | null;
}

export interface ReportedAllowance {
  quotaId: string;
  sourceQuotaId: string | null;
  label: string;
  unit: "requests" | "credits" | "completions" | "unknown";
  selected: boolean;
  entitlement: number | null;
  remaining: number | null;
  remainingPercent: number | null;
  remainingPercentSource: "reported" | "quantity-estimate" | "unknown";
  unlimited: boolean;
  overageCount: number | null;
  overagePermitted: boolean | null;
  /** Absolute AI credits consumed this period; token-billed seats report it without an allowance. */
  creditsUsed: number | null;
  resetsAt: string | null;
}

export type SubscriptionUsage = {
  plan: string | null;
  checkedAt: string;
  allowed: boolean | null;
  limitReached: boolean | null;
  credits?: { unlimited: boolean; balance: string | null };
  resets?: { available: number };
  /** Prepaid money rather than allowance windows; amounts are in currency units. */
  balance?: { currency: string; available: number; monthSpend: number | null };
  /** Provider facts outside allowance windows, including extra-usage availability. */
  details?: { label: string; value: string }[];
  /** Account snapshots, distinct from per-call charges or session usage. */
  allowances?: ReportedAllowance[];
  windows: { periodBasis?: "calendar-month-estimate"; limitName: string; meteredFeature: string | null; kind: "primary" | "secondary"; usedPercent: number; durationSeconds: number | null; resetsAt: string | null; limitReached?: boolean }[];
};
