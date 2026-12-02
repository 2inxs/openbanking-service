import { useState } from "react";
import { ArrowRight, ChevronDown } from "lucide-react";
import type { Account, Transaction } from "./api";
import { accountName, bankName, date, money } from "./format";
import { useTransactions } from "./hooks";
import {
  Direction,
  Empty,
  Loading,
  Modal,
  Notice,
  PanelHeading,
  Status,
} from "./components";

export default function Ledger({
  accounts,
  selected,
  onSelect,
  from,
  to,
  revision,
  compact = false,
  onAll,
}: {
  accounts: Account[];
  selected: string;
  onSelect: (id: string) => void;
  from: string;
  to: string;
  revision: number;
  compact?: boolean;
  onAll?: () => void;
}) {
  const [status, setStatus] = useState("");
  const [detail, setDetail] = useState<Transaction | null>(null);
  const page = useTransactions(selected, from, to, status, revision);
  const items = compact ? page.items.slice(0, 5) : page.items;
  return (
    <section className="panel ledger">
      <PanelHeading
        title={compact ? "Последние операции" : "История операций"}
        note="По дате операции · время московское"
        action={
          compact && (
            <button className="text-button" onClick={onAll}>
              Все операции <ArrowRight />
            </button>
          )
        }
      />
      {accounts.length > 0 && (
        <div className="ledger-filters">
          <label className="select-label">
            <span className="sr-only">Счёт операций</span>
            <select
              aria-label="Счёт операций"
              value={selected}
              onChange={(e) => onSelect(e.target.value)}
            >
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {accountName(a)} · {a.currency} · {a.number.slice(-4)}
                </option>
              ))}
            </select>
          </label>
          <div className="segments" aria-label="Статус операций">
            {[
              ["", "Все"],
              ["booked", "Проведены"],
              ["pending", "В ожидании"],
              ["rejected", "Отклонены"],
            ].map(([value, name]) => (
              <button
                key={value}
                aria-pressed={status === value}
                onClick={() => setStatus(value)}
              >
                {name}
              </button>
            ))}
          </div>
        </div>
      )}
      {page.error && (
        <div className="panel-inset">
          <Notice warning>{page.error}</Notice>
        </div>
      )}
      {!selected ? (
        <Empty title="Пока нет счетов">
          Подключите банк, чтобы получить счета и операции
        </Empty>
      ) : page.loading && !items.length ? (
        <Loading />
      ) : !items.length && !page.error ? (
        <Empty title="За этот период операций нет">
          Попробуйте выбрать другой период или статус
        </Empty>
      ) : (
        items.length > 0 && (
          <>
            <div className="table-scroll">
              <table>
                <thead>
                  <tr>
                    <th>Операция</th>
                    <th>Дата</th>
                    <th>Статус</th>
                    <th className="numeric">Сумма</th>
                    <th>
                      <span className="sr-only">Подробнее</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((t) => (
                    <tr key={t.id}>
                      <td>
                        <div className="transaction-name">
                          <Direction amount={t.amount} />
                          <div>
                            <button
                              className="row-link"
                              onClick={() => setDetail(t)}
                            >
                              {t.merchant_name ||
                                t.description ||
                                "Банковская операция"}
                            </button>
                            <span className="transaction-source">
                              {t.source === "statement"
                                ? "Из выписки"
                                : "Open Banking"}
                              {t.mcc ? ` · MCC ${t.mcc}` : ""}
                            </span>
                            <div className="mobile-transaction-meta">
                              <span>{date(t.occurred_at)}</span>
                              <Status value={t.status} />
                            </div>
                          </div>
                        </div>
                      </td>
                      <td className="date-cell">{date(t.occurred_at)}</td>
                      <td>
                        <Status value={t.status} />
                      </td>
                      <td
                        className={`numeric money ${!t.amount.startsWith("-") ? "positive" : ""}`}
                      >
                        {money(t.amount, t.currency, true)}
                      </td>
                      <td>
                        <button
                          className="icon-button row-open"
                          onClick={() => setDetail(t)}
                          aria-label={`Подробнее: ${t.merchant_name || t.description || "операция"}`}
                        >
                          <ArrowRight />
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {!compact && (
              <footer className="table-footer">
                <span>
                  Показано: {page.items.length}
                  {page.hasMore ? " · есть ещё" : ""}
                </span>
                {page.hasMore && (
                  <button
                    className="button secondary"
                    onClick={page.more}
                    disabled={page.loading}
                  >
                    {page.loading ? "Загрузка…" : "Показать ещё"}
                    <ChevronDown />
                  </button>
                )}
              </footer>
            )}
          </>
        )
      )}
      {detail && (
        <Modal title="Детали операции" onClose={() => setDetail(null)}>
          <div className="detail-body">
            <span className="detail-amount">
              {money(detail.amount, detail.currency, true)}
            </span>
            <h3>
              {detail.merchant_name ||
                detail.description ||
                "Банковская операция"}
            </h3>
            <Status value={detail.status} />
            <dl className="details">
              <div>
                <dt>Счёт</dt>
                <dd>
                  {accountName(
                    accounts.find((a) => a.id === detail.account_id) || {
                      name: "",
                      number: "",
                    },
                  )}
                </dd>
              </div>
              <div>
                <dt>Дата операции</dt>
                <dd>{date(detail.occurred_at, true)}</dd>
              </div>
              <div>
                <dt>Дата проведения</dt>
                <dd>
                  {detail.booked_at
                    ? date(detail.booked_at, true)
                    : "Не проведена"}
                </dd>
              </div>
              <div>
                <dt>Дата валютирования</dt>
                <dd>
                  {detail.value_at ? date(detail.value_at) : "Не указана"}
                </dd>
              </div>
              <div>
                <dt>Источник</dt>
                <dd>
                  {detail.source === "statement"
                    ? "Выписка"
                    : bankName(
                        accounts.find((a) => a.id === selected)?.bank_code ||
                          "",
                      )}
                </dd>
              </div>
              {detail.description && (
                <div>
                  <dt>Описание</dt>
                  <dd>{detail.description}</dd>
                </div>
              )}
              {detail.original_amount && (
                <div>
                  <dt>Исходная сумма</dt>
                  <dd>
                    {money(
                      detail.original_amount,
                      detail.original_currency || detail.currency,
                    )}
                  </dd>
                </div>
              )}
              {detail.external_transaction_id && (
                <div>
                  <dt>ID операции банка</dt>
                  <dd className="break">{detail.external_transaction_id}</dd>
                </div>
              )}
            </dl>
            {detail.status === "pending" && (
              <Notice>
                Операция ожидает подтверждения банка и пока не участвует в
                доходах и расходах
              </Notice>
            )}
          </div>
        </Modal>
      )}
    </section>
  );
}
