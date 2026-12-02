import type { Page } from "@playwright/test";
import type { Account, Summary, Transaction } from "../src/api";

export const connectionID = "00000000-0000-4000-8000-000000000200";
export const accounts: Account[] = [
  {
    id: "00000000-0000-4000-8000-000000000301",
    bank_code: "mockbank",
    connection_id: connectionID,
    external_account_id: "acc-001",
    number: "40817810000000000001",
    name: "Основной счёт",
    type: "current",
    status: "active",
    currency: "RUB",
    balance: "284750.50",
    balance_as_of: "2026-12-02T09:30:00Z",
  },
  {
    id: "00000000-0000-4000-8000-000000000302",
    bank_code: "mockbank",
    connection_id: connectionID,
    external_account_id: "acc-002",
    number: "40817840000000000002",
    name: "Валютный счёт",
    type: "savings",
    status: "active",
    currency: "USD",
    balance: "6500.00",
    balance_as_of: "2026-12-02T09:30:00Z",
  },
  {
    id: "00000000-0000-4000-8000-000000000303",
    bank_code: "mockbank",
    connection_id: connectionID,
    external_account_id: "acc-003",
    number: "40817978000000000003",
    name: "Накопления",
    type: "savings",
    status: "active",
    currency: "EUR",
    balance: "1200.00",
    balance_as_of: "2026-12-01T18:00:00Z",
  },
];
export const transactions: Transaction[] = [
  {
    id: "tx-1",
    merchant_name: "Зарплата",
    description: "Зачисление заработной платы",
    status: "booked",
    amount: "185000.00",
    occurred_at: "2026-12-02T09:00:00Z",
  },
  {
    id: "tx-2",
    merchant_name: "ВкусВилл",
    description: "Покупка продуктов",
    status: "booked",
    amount: "-3850.90",
    occurred_at: "2026-12-02T08:30:00Z",
  },
  {
    id: "tx-3",
    merchant_name: "Кофейня на углу",
    description: "Оплата покупки",
    status: "pending",
    amount: "-420.00",
    occurred_at: "2026-12-01T15:00:00Z",
  },
  {
    id: "tx-4",
    merchant_name: "Аренда квартиры",
    description: "Перевод по реквизитам",
    status: "booked",
    amount: "-32000.00",
    occurred_at: "2026-12-01T11:00:00Z",
  },
  {
    id: "tx-5",
    merchant_name: "Перевод",
    description: "Отменённый перевод",
    status: "rejected",
    amount: "-8000.00",
    occurred_at: "2026-12-01T09:00:00Z",
  },
].map((t) => ({
  ...t,
  account_id: accounts[0].id,
  source: "open_banking",
  currency: "RUB",
  original_amount: null,
  original_currency: null,
  value_at: null,
  booked_at: t.status === "booked" ? t.occurred_at : null,
  mcc: t.id === "tx-2" ? "5411" : "",
  external_transaction_id: t.id,
  statement_import_id: null,
}));
export const summary: Summary = {
  currency: "RUB",
  total_balance: "987350.50",
  total_income: "185000.00",
  total_expense: "-68450.00",
  net_flow: "116550.00",
  accounts_included: 3,
  accounts_without_balance: 0,
  rate_dates: ["2026-12-01", "2026-12-02"],
  account_balances: accounts.map((a, i) => ({
    account_id: a.id,
    currency: a.currency,
    original_balance: a.balance!,
    converted_amount: ["284750.50", "585000.00", "117600.00"][i],
    balance_as_of: a.balance_as_of!,
    rate_date: "2026-12-02",
  })),
};

export async function mockAPI(page: Page) {
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname.replace("/api/v1", "");
    const json = (body: unknown, status = 200) =>
      route.fulfill({ json: body, status });
    if (path === "/health") return json({ status: "ok" });
    if (path === "/accounts") return json({ items: accounts });
    if (path === "/analytics/summary") return json(summary);
    if (path === "/transactions") {
      const status = url.searchParams.get("status");
      const items = (
        url.searchParams.get("account_id") === accounts[0].id
          ? transactions
          : []
      ).filter((t) => !status || t.status === status);
      return json({
        items: url.searchParams.has("cursor")
          ? [
              {
                ...transactions[0],
                id: "next-page",
                merchant_name: "Следующая страница",
              },
            ]
          : items,
        next_cursor: url.searchParams.has("cursor") ? null : "signed+/cursor=",
        has_more: !url.searchParams.has("cursor"),
      });
    }
    if (
      (path === "/bank-connections" && route.request().method() === "POST") ||
      path === `/bank-connections/${connectionID}`
    )
      return json({
        id: connectionID,
        bank_code: "mockbank",
        status: "active",
        last_synced_at: "2026-12-02T09:30:00Z",
      });
    if (path.endsWith("/sync"))
      return json({
        connection_id: connectionID,
        accounts_synced: 3,
        transactions_imported: 2,
        transactions_updated: 1,
        transactions_skipped: 5,
        transactions_conflicted: 1,
        pending_recheck_incomplete: true,
        synced_at: "2026-12-02T10:00:00Z",
        status_conflicts: [
          {
            account_id: accounts[0].id,
            transaction_id: "tx-conflict",
            stored_status: "booked",
            bank_status: "rejected",
          },
        ],
      });
    if (path === "/statements/import")
      return json({
        import_id: "import-test",
        account_id: accounts[0].id,
        status: "completed",
        imported_count: 7,
        skipped_count: 2,
        error_count: 0,
      });
    if (path.startsWith("/rates/"))
      return json({
        currency_code: path.split("/").pop(),
        rub_per_unit: "90.0000",
        rate_date: url.searchParams.get("date") || "2026-12-02",
      });
    return json({ code: "test.unexpected_route", message: path }, 500);
  });
}
