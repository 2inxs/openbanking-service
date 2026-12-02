import { ArrowDownLeft, ArrowRight, ArrowUpRight, Wallet } from "lucide-react";
import type { Account, Summary } from "./api";
import { accountName, bankName, date, money } from "./format";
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
  const maxBalance = s
    ? Math.max(
        ...s.account_balances.map((b) => Math.abs(Number(b.converted_amount))),
        1,
      )
    : 1;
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
          <div className="metric-label">
            Общий остаток <Wallet aria-hidden="true" />
          </div>
          <strong>{s ? money(s.total_balance, currency) : "—"}</strong>
          <span>По последним данным счетов</span>
        </div>
        <div className="metric">
          <div className="metric-label">
            Доходы <ArrowDownLeft aria-hidden="true" />
          </div>
          <strong className="positive">
            {s ? money(s.total_income, currency) : "—"}
          </strong>
          <span>Проведённые операции за период</span>
        </div>
        <div className="metric">
          <div className="metric-label">
            Расходы <ArrowUpRight aria-hidden="true" />
          </div>
          <strong>{s ? money(s.total_expense, currency) : "—"}</strong>
          <span>Проведённые операции за период</span>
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
            Подключите демонстрационный банк, затем запустите синхронизацию.
            После этого можно загружать выписки и смотреть аналитику.
          </Empty>
        </section>
      ) : (
        <div className="overview-grid">
          <section className="panel flow-panel">
            <PanelHeading
              title="Доходы и расходы"
              note={`В ${currency} · только проведённые операции`}
              action={<span className="quiet-label">За выбранный период</span>}
            />
            {summary.loading ? (
              <Loading />
            ) : s ? (
              <>
                <div
                  className="flow-chart"
                  role="img"
                  aria-label={`Доходы: ${money(s.total_income, currency)}. Расходы: ${money(s.total_expense, currency)}.`}
                >
                  <div className="chart-rule rule-top" />
                  <div className="chart-rule rule-middle" />
                  <div className="chart-rule rule-bottom" />
                  <div className="flow-column">
                    <strong>{money(s.total_income, currency)}</strong>
                    <div className="bar-space">
                      <div
                        className="flow-bar income-bar"
                        style={{
                          height: `${Math.min(100, (Math.abs(Number(s.total_income)) / maxFlow) * 100)}%`,
                        }}
                      />
                    </div>
                    <span>
                      <i className="legend-dot income-dot" />
                      Доходы
                    </span>
                  </div>
                  <div className="flow-column">
                    <strong>{money(s.total_expense, currency)}</strong>
                    <div className="bar-space">
                      <div
                        className="flow-bar expense-bar"
                        style={{
                          height: `${Math.min(100, (Math.abs(Number(s.total_expense)) / maxFlow) * 100)}%`,
                        }}
                      />
                    </div>
                    <span>
                      <i className="legend-dot expense-dot" />
                      Расходы
                    </span>
                  </div>
                </div>
                <footer className="flow-footer">
                  <div>
                    <span>Разница за период</span>
                    <strong
                      className={s.net_flow.startsWith("-") ? "" : "positive"}
                    >
                      {money(s.net_flow, currency, true)}
                    </strong>
                  </div>
                  <p>
                    Ожидающие и отклонённые
                    <br />
                    операции в расчёт не входят
                  </p>
                </footer>
              </>
            ) : (
              <Empty title="Сводка недоступна">
                Обновите данные или проверьте наличие курсов валют
              </Empty>
            )}
          </section>
          <section className="panel balance-panel">
            <PanelHeading
              title="Остатки по счетам"
              note={
                s
                  ? `В ${currency} · ${s.accounts_included} сч.`
                  : "Актуальные остатки"
              }
            />
            {summary.loading ? (
              <Loading />
            ) : s && s.account_balances.length ? (
              <div className="balance-list">
                {s.account_balances.slice(0, 4).map((b) => {
                  const a = accounts.find((a) => a.id === b.account_id);
                  return (
                    <button
                      className="balance-item"
                      key={b.account_id}
                      onClick={() => onAccount(b.account_id)}
                    >
                      <div>
                        <span className="bank-letter">
                          {(a?.bank_code || "Б").slice(0, 1).toUpperCase()}
                        </span>
                        <div>
                          <strong>{a ? accountName(a) : "Счёт"}</strong>
                          <span>
                            {a ? bankName(a.bank_code) : ""} ·{" "}
                            {a?.number.slice(-4)}
                          </span>
                        </div>
                        <ArrowUpRight />
                      </div>
                      <strong className="money">
                        {money(b.converted_amount, currency)}
                      </strong>
                      <div className="balance-track">
                        <span
                          style={{
                            width: `${(Math.abs(Number(b.converted_amount)) / maxBalance) * 100}%`,
                          }}
                        />
                      </div>
                      <small>
                        Остаток: {date(b.balance_as_of)} · курс:{" "}
                        {date(b.rate_date)}
                      </small>
                    </button>
                  );
                })}
              </div>
            ) : (
              <Empty title="Нет данных об остатках">
                Они появятся после синхронизации банка
              </Empty>
            )}
            {!!s?.accounts_without_balance && (
              <p className="panel-note">
                Без данных об остатке: {s.accounts_without_balance}. В общий
                остаток не включены.
              </p>
            )}
            {s && s.account_balances.length > 4 && (
              <p className="panel-note">
                Показаны 4 из {s.account_balances.length} счетов
              </p>
            )}
          </section>
        </div>
      )}
      {!!s?.rate_dates.length && (
        <p className="data-footnote">
          Курсы в расчёте: {s.rate_dates.map((d) => date(d)).join(", ")}.
          Остатки показаны на даты обновления, доходы и расходы — за выбранный
          период.
        </p>
      )}
    </>
  );
}
