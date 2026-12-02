export interface Account {
  id: string;
  bank_code: string;
  connection_id: string | null;
  external_account_id: string | null;
  number: string;
  name: string;
  type: string;
  status: string;
  currency: string;
  balance: string | null;
  balance_as_of: string | null;
}
export interface Transaction {
  id: string;
  account_id: string;
  source: string;
  status: string;
  amount: string;
  currency: string;
  original_amount: string | null;
  original_currency: string | null;
  booked_at: string | null;
  value_at: string | null;
  occurred_at: string;
  description: string;
  merchant_name: string;
  mcc: string;
  external_transaction_id: string | null;
  statement_import_id: string | null;
}
export interface TransactionPage {
  items: Transaction[];
  next_cursor: string | null;
  has_more: boolean;
}
export interface Summary {
  currency: string;
  total_balance: string;
  total_income: string;
  total_expense: string;
  net_flow: string;
  accounts_included: number;
  accounts_without_balance: number;
  rate_dates: string[];
  account_balances: {
    account_id: string;
    original_balance: string;
    currency: string;
    converted_amount: string;
    balance_as_of: string;
    rate_date: string;
  }[];
}
export interface Connection {
  id: string;
  bank_code: string;
  status: string;
  last_synced_at: string | null;
}
export interface SyncReport {
  accounts_synced: number;
  transactions_imported: number;
  transactions_updated: number;
  transactions_skipped: number;
  transactions_conflicted: number;
  pending_recheck_incomplete: boolean;
  synced_at: string;
  status_conflicts?: {
    account_id: string;
    transaction_id: string;
    stored_status: string;
    bank_status: string;
  }[];
}
export interface ImportReport {
  import_id: string;
  account_id: string;
  status: string;
  imported_count: number;
  skipped_count: number;
  error_count: number;
}
export interface RowError {
  row: number;
  message: string;
}
export interface Rate {
  currency_code: string;
  rate_date: string;
  rub_per_unit: string;
}

export class ApiError extends Error {
  constructor(
    message: string,
    public status = 0,
    public code = "",
    public rowErrors: RowError[] = [],
  ) {
    super(message);
  }
}

export async function request<T>(
  path: string,
  options: RequestInit = {},
): Promise<T> {
  const controller = new AbortController();
  const abort = () => controller.abort();
  options.signal?.addEventListener("abort", abort, { once: true });
  if (options.signal?.aborted) controller.abort();
  const timer = setTimeout(abort, 60_000);
  try {
    const response = await fetch(`/api/v1${path}`, {
      ...options,
      signal: controller.signal,
      headers: { Accept: "application/json", ...options.headers },
    });
    const body = await response.json().catch(() => null);
    if (!response.ok)
      throw new ApiError(
        body?.message || `Сервис вернул ошибку ${response.status}`,
        response.status,
        body?.code,
        body?.row_errors,
      );
    if (body === null)
      throw new ApiError(
        "Сервис вернул неожиданный ответ. Проверьте адрес API.",
      );
    return body as T;
  } catch (error) {
    if (error instanceof ApiError || options.signal?.aborted) throw error;
    throw new ApiError(
      controller.signal.aborted
        ? "Сервис не ответил за минуту. Результат запроса неизвестен — обновите данные перед повтором."
        : "Нет связи с сервисом. Проверьте, что API запущен, и попробуйте ещё раз.",
    );
  } finally {
    clearTimeout(timer);
    options.signal?.removeEventListener("abort", abort);
  }
}
export const post = <T>(path: string, body?: unknown) =>
  request<T>(path, {
    method: "POST",
    ...(body === undefined
      ? {}
      : {
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        }),
  });
export const errorMessage = (error: unknown) =>
  error instanceof Error ? error.message : "Не удалось выполнить запрос";

export function transactionQuery(
  account: string,
  from: string,
  to: string,
  status: string,
  cursor?: string,
) {
  const q = new URLSearchParams({ account_id: account, from, to, limit: "20" });
  if (status) q.set("status", status);
  if (cursor) q.set("cursor", cursor);
  return `/transactions?${q}`;
}
