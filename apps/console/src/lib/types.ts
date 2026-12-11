// API sözleşmesi (backend JSON şemalarının TypeScript karşılıkları).

// ---------------------------------------------------------------- İzleme (admin/monitoring)

export interface ProviderHealth {
  code: string;
  name: string;
  group: "bank" | "participation" | "psp" | "intl";
  attempts1h: number;
  approved1h: number;
  errors1h: number;
  declined1h: number;
  attempts24h: number;
  approved24h: number;
  errors24h: number;
  avgLatencyMs1h: number | null;
  p95LatencyMs1h: number | null;
  lastSuccessAt: string | null;
  lastErrorAt: string | null;
  lastAttemptAt: string | null;
  status: "ok" | "degraded" | "down" | "idle";
  activeAccounts: number;
}

export interface MonitoringPoint {
  bucket: string;
  attempts: number;
  approved: number;
  errors: number;
  avgLatencyMs: number | null;
}

export interface MonitoringLog {
  id: number;
  createdAt: string;
  merchantId: string;
  merchantName: string;
  paymentId: string;
  accountId: string;
  accountName: string;
  providerCode: string;
  op: string;
  status: string;
  errorKind: string;
  code: string;
  message: string;
  latencyMs: number;
}

export interface MonitoringOverview {
  paymentsByStatus24h: Record<string, number>;
  livePayments24h: number;
  testPayments24h: number;
  stuckPending: number;
  webhookPending: number;
  webhookFailed24h: number;
  recurringDue: number;
  recurringPastDue: number;
  subscriptionsPastDue: number;
  merchantsPendingApproval: number;
  merchantsActive: number;
}

export interface Merchant {
  id: string;
  tenantId: string;
  name: string;
  legalName: string;
  taxOffice: string;
  taxNumber: string;
  email: string;
  phone: string;
  website: string;
  status: "pending" | "active" | "suspended";
  liveEnabled: boolean;
  settings: { installmentFeePassthrough?: boolean } & Record<string, unknown>;
  createdAt: string;
}

export interface CredentialField {
  key: string;
  label: string;
  secret: boolean;
  required: boolean;
  help?: string;
  placeholder?: string;
  type?: "text" | "password" | "select";
  options?: { value: string; label: string }[];
  default?: string;
}

export type Capability = "sale" | "sale3d" | "preauth" | "preauth3d" | "postauth" | "cancel" | "refund" | "search" | "pointsSale" | "pointsRefund" | "pointsInquiry" | "insuranceSale" | "wallet";

export interface ProviderDef {
  code: string;
  name: string;
  group: "bank" | "participation" | "psp" | "intl";
  family: string;
  issuerKey?: string;
  description: string;
  credentialFields: CredentialField[];
  capabilities: Capability[];
  notes?: string[];
  docsUrl?: string;
  threeDModels?: string[];
  maxInstallment: number;
  currencies: string[];
  color?: string;
}

export interface Account {
  id: string;
  merchantId: string;
  providerCode: string;
  providerName: string;
  group: string;
  name: string;
  environment: "test" | "live";
  status: "active" | "disabled";
  priority: number;
  weight: number;
  currencies: string[];
  minAmount: number;
  maxAmount: number | null;
  secureMode: "required" | "optional" | "off";
  capabilities: Capability[];
  credentials: Record<string, string>;
  rateCount: number;
  lastVerifiedAt: string | null;
  lastVerifyOk: boolean | null;
  lastVerifyMessage: string;
  createdAt: string;
}

export interface Rate {
  cardType: "credit" | "debit" | "prepaid";
  origin: "domestic" | "foreign";
  installment: number;
  rate: number;
  fixedFee: number;
  payoutDays: number;
}

export interface Payment {
  id: string;
  merchantId?: string;
  mode: "test" | "live";
  status: string;
  kind: "sale" | "preauth";
  amount: number;
  currency: string;
  installment: number;
  capturedAmount: number;
  refundedAmount: number;
  secure: boolean;
  merchantOrderId: string;
  description: string;
  provider?: { code: string; accountId: string };
  authCode?: string;
  rrn?: string;
  card?: { bin: string; last4: string; brand?: string; type?: string; family?: string; issuer?: string; origin?: string };
  commission?: { rate: number; amount: number; net: number };
  pointsUsed?: number;
  error?: { kind: string; code?: string; message: string };
  customer?: Record<string, string>;
  metadata?: Record<string, unknown>;
  attempts?: Attempt[];
  transactions?: Txn[];
  createdAt: string;
  completedAt?: string;
}

export interface Attempt {
  id: number;
  seq: number;
  op: string;
  accountId: string;
  providerCode: string;
  providerOrderId: string;
  status: string;
  errorKind: string;
  code: string;
  message: string;
  latencyMs: number;
  createdAt: string;
}

export interface Txn {
  id: string;
  type: "capture" | "cancel" | "refund";
  amount: number;
  status: "approved" | "declined" | "error";
  code: string;
  message: string;
  rrn: string;
  createdBy: string;
  createdAt: string;
}

export interface Summary {
  count: number;
  successCount: number;
  failedCount: number;
  pendingCount: number;
  cancelledCount: number;
  grossVolume: number;
  refundedVolume: number;
  netVolume: number;
  commission: number;
  successRate: number;
}
export interface Breakdown {
  key: string;
  count: number;
  success: number;
  volume: number;
  commission: number;
  successRate: number;
}
export interface Report {
  summary: Summary;
  daily: { day: string; count: number; success: number; volume: number }[];
  providers: Breakdown[];
  cardTypes: Breakdown[];
  origins: Breakdown[];
  installments: Breakdown[];
  issuers: Breakdown[];
  merchants?: Breakdown[];
}

export interface ListResp<T> {
  data: T[];
  total?: number;
}

// ---- Abonelik ----

export interface Plan {
  code: string;
  name: string;
  description: string;
  /** kuruş, KDV hariç */
  priceMonthly: number;
  /** null = sınırsız */
  dailyLimit: number | null;
  features: string[];
  highlighted: boolean;
  active: boolean;
  isDefault: boolean;
  sortOrder: number;
  subscribers?: number;
}

export interface Subscription {
  merchantId: string;
  planCode: string;
  priceMonthly: number;
  source: "merchant" | "admin" | "system";
  startedAt: string;
  agreementVersion: string;
  agreementHash: string;
  acceptedAt: string | null;
  acceptedBy: string;
  acceptedIp: string;
  status: "active" | "past_due";
  currentPeriodStart: string | null;
  currentPeriodEnd: string | null;
  pastDueSince: string | null;
  retryCount: number;
  nextRetryAt: string | null;
}

export interface BillingInvoice {
  id: string;
  merchantId: string;
  merchantName?: string;
  kind: "new" | "upgrade" | "renewal" | "card_update";
  planCode: string;
  planName: string;
  periodStart: string | null;
  periodEnd: string | null;
  subtotal: number;
  vatRate: number;
  vat: number;
  total: number;
  status: "open" | "paid" | "failed" | "void";
  paymentId: string | null;
  checkoutUrl?: string;
  attempts: number;
  lastError: string;
  createdAt: string;
  paidAt: string | null;
}

export interface BillingState {
  autoCharge: boolean;
  card: { last4: string; brand: string; expMonth: string; expYear: string } | null;
  invoices: BillingInvoice[];
  vatRate: number;
}

export interface SubscribeResult {
  status: "active" | "payment_required";
  subscription?: Subscription;
  invoice?: BillingInvoice;
  checkoutUrl?: string;
  message?: string;
}

export interface SavedCard {
  id: string;
  mode: "test" | "live";
  customerRef: string;
  status: string;
  bin: string;
  last4: string;
  brand: string;
  type: string;
  issuer: string;
  origin: string;
  expMonth: string;
  expYear: string;
  holder: string;
  lastUsedAt: string | null;
  createdAt: string;
}

export interface RecurringRun {
  id: number;
  cycle: number;
  attempt: number;
  paymentId: string | null;
  status: string;
  amount: number;
  error: string;
  createdAt: string;
}

export interface RecurringPlan {
  id: string;
  mode: "test" | "live";
  cardId: string;
  customerRef: string;
  amount: number;
  currency: string;
  description: string;
  interval: "day" | "week" | "month" | "year";
  intervalCount: number;
  startAt: string;
  nextRunAt: string | null;
  status: "active" | "paused" | "past_due" | "cancelled" | "completed";
  runCount: number;
  maxRuns: number | null;
  retryCount: number;
  maxRetries: number;
  retryHours: number;
  lastPaymentId: string | null;
  lastError: string;
  metadata: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
  cancelledAt: string | null;
  card?: SavedCard;
  runs?: RecurringRun[];
}

export interface SubscriptionChange {
  id: number;
  planCode: string;
  planName: string;
  priceMonthly: number;
  dailyLimit: number | null;
  source: "merchant" | "admin" | "system";
  agreementVersion: string;
  agreementHash: string;
  agreementText?: string;
  actor: string;
  actorIp: string;
  userAgent: string;
  note: string;
  createdAt: string;
}

export interface SubscriptionState {
  subscription: Subscription | null;
  plan: Plan;
  usage: { date: string; used: number; limit: number | null; resetsAt: string };
  changes: SubscriptionChange[];
  agreementVersion: string;
  billing?: BillingState;
}

export interface Agreement {
  version: string;
  title: string;
  text: string;
  hash?: string;
}

export interface ApiKey {
  id: string;
  name: string;
  mode: "test" | "live";
  keyPrefix: string;
  ipAllowlist: string[];
  lastUsedAt: string | null;
  revokedAt: string | null;
  createdAt: string;
  createdBy: string;
}
