import { ArrowRight } from "lucide-react";
import type { Account, Summary } from "./api";
import { accountName, bankName, date, money, shortDate } from "./format";
import { Empty, Loading, Notice, PanelHeading } from "./components";
import { useApi } from "./hooks";

export default function Dashboard({
  accounts,
  from,
  to,
  currency,
  revision,
  onAccount,
  onConnect,
}: {
  accounts: Account[];
  from: string;
  to: string;
  currency: string;
  revision: number;
  onAccount: (id: string) => void;
  onConnect: () => void;
}) {
  const summary = useApi<Summary>(
    accounts.length
      ? `/analytics/summary?${new URLSearchParams({ currency, from, to })}`
      : null,
    revision,
  );
  const s = summary.data;
  const maxFlow = s
    ? Math.max(
        Math.abs(Number(s.total_income)),
        Math.abs(Number(s.total_expense)),
        1,
      )
    : 1;
  const hasFlow =
    s && (Number(s.total_income) !== 0 || Number(s.total_expense) !== 0);
  return (
    <>
      {summary.error && (
        <Notice warning>
          {summary.error} Остатки в исходных валютах доступны в разделе «Счета».
        </Notice>
      )}
      <section
        className="metrics"
        aria-label="Финансовая сводка"
        aria-busy={summary.loading}
      >
        <div className="metric main-metric">
          <div className="metric-label">Остаток по счетам</div>
          <strong>{s ? money(s.total_balance, currency) : "—"}</strong>
          <span>На даты последнего обновления</span>
        </div>
        <div className="metric">
          <div className="metric-label">Доходы за период</div>
          <strong className="positive">
            {s ? money(s.total_income, currency) : "—"}
          </strong>
          <span>Только проведённые операции</span>
        </div>
        <div className="metric">
          <div className="metric-label">Расходы за период</div>
          <strong>{s ? money(s.total_expense, currency) : "—"}</strong>
          <span>Только проведённые операции</span>
        </div>
      </section>
      {!accounts.length ? (
        <section className="panel">
          <Empty
            title="Все ваши счета начнутся здесь"
            action={
              <button className="button primary" onClick={onConnect}>
                Подключить Mock Bank <ArrowRight />
              </button>
            }
          >
            Подключите банк и запустите синхронизацию, чтобы получить счета и
            операции
          </Empty>
        </section>
      ) : (
        <div className="overview-grid">
          <section className="panel flow-panel">
            <PanelHeading
              title="Движение за период"
              note={`Проведённые операции · ${currency}`}
            />
            {summary.loading ? (
              <Loading />
            ) : s ? (
              <>
                {hasFlow ? (
                  <div
                    className="flow-comparison"
                    role="img"
                    aria-label={`Доходы: ${money(s.total_income, currency)}. Расходы: ${money(s.total_expense, currency)}.`}
                  >
                    {[
                      ["Доходы", s.total_income, "income"],
                      ["Расходы", s.total_expense, "expense"],
                    ].map(([label, amount, kind]) => (
                      <div className="flow-row" key={kind}>
                        <span>{label}</span>
                        <strong>{money(amount, currency)}</strong>
                        <div className="flow-track">
                          <span
                            className={kind}
                            style={{
                              width: `${Math.min(100, (Math.abs(Number(amount)) / maxFlow) * 100)}%`,
                            }}
                          />
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <p className="flow-empty">
                    За выбранный период нет проведённых операций
                  </p>
                )}
                <div className="flow-result">
                  <span>Разница доходов и расходов</span>
                  <strong
                    className={s.net_flow.startsWith("-") ? "" : "positive"}
                  >
                    {money(s.net_flow, currency, true)}
                  </strong>
                </div>
                <p className="calculation-note">
                  Ожидающие и отклонённые операции не учитываются
                </p>
              </>
            ) : (
              <p className="flow-empty">
                Сводка недоступна — проверьте наличие курсов валют
              </p>
            )}
          </section>
          <section className="panel balance-panel">
            <PanelHeading
              title="Счета"
              note={s ? `Остатки в ${currency}` : undefined}
            />
            {summary.loading ? (
              <Loading />
            ) : s && s.account_balances.length ? (
              <div className="balance-list">
                {s.account_balances.map((b) => {
                  const a = accounts.find((a) => a.id === b.account_id);
                  return (
                    <button
                      className="balance-item"
                      key={b.account_id}
                      onClick={() => onAccount(b.account_id)}
                    >
                      <span className="balance-identity">
                        <strong>{a ? accountName(a) : "Счёт"}</strong>
                        <small>
                          {a ? bankName(a.bank_code) : ""} ·{" "}
                          {a?.number.slice(-4)}
                        </small>
                      </span>
                      <span className="balance-amount">
                        <strong>{money(b.converted_amount, currency)}</strong>
                        <small>
                          Остаток {shortDate(b.balance_as_of)} · ЦБ{" "}
                          {shortDate(b.rate_date)}
                        </small>
                      </span>
                    </button>
                  );
                })}
              </div>
            ) : (
              <p className="flow-empty">Данные об остатках пока не получены</p>
            )}
            {!!s?.accounts_without_balance && (
              <p className="panel-note">
                Без данных об остатке: {s.accounts_without_balance}. В сумму не
                включены.
              </p>
            )}
          </section>
        </div>
      )}
      {!!s?.rate_dates.length && (
        <details className="calculation-details">
          <summary>Даты расчёта</summary>
          <p>
            Курсы ЦБ: {s.rate_dates.map((d) => date(d)).join(", ")}. Остатки —
            на даты обновления, доходы и расходы — за выбранный период.
          </p>
        </details>
      )}
    </>
  );
}
