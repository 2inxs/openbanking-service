import { useState } from "react";
import { ArrowRight, Building2, RefreshCw } from "lucide-react";
import { errorMessage, post, type Connection, type SyncReport } from "./api";
import { bankName, date, statusLabel } from "./format";
import { Empty, Loading, Notice, PanelHeading, Status } from "./components";
import { useApi } from "./hooks";

export const demoBanks = [
    { code: "mockbank", name: "Mock Bank" },
    { code: "northbank", name: "Северный банк" },
];

export function ConnectForm({onConnected,}: {
    onConnected: (connection: Connection) => void;
}) {
    const [busy, setBusy] = useState("");
    const [error, setError] = useState("");

    async function connect(code: string) {
        if (busy) return;
        setBusy(code);
        setError("");
        try {
            onConnected(
                await post<Connection>("/bank-connections", { bank_code: code }),
            );
        } catch (e) {
            setError(errorMessage(e));
        } finally {
            setBusy("");
        }
    }

    return (
        <div className="connect-body">
            <p>
                Получите счета и операции из демонстрационных банков. После
                подключения запустите синхронизацию в разделе «Банки».
            </p>
            <p className="help-text">
                Используется текущий пользователь, настроенный на сервере. Банковский
                пароль вводить не нужно.
            </p>
            {error && <Notice warning>{error}</Notice>}
            <ul className="bank-options">
                {demoBanks.map((bank) => (
                    <li key={bank.code} className="bank-option">
                        <div className="bank-connect">
              <span className="bank-icon">
                <Building2 />
              </span>
                            <div>
                                <h3>{bank.name}</h3>
                                <span>Демонстрационный банк</span>
                            </div>
                        </div>
                        <button
                            className="button primary"
                            disabled={!!busy}
                            onClick={() => connect(bank.code)}
                            aria-label={`Подключить ${bank.name}`}
                        >
                            {busy === bank.code ? "Подключаем…" : "Подключить"}
                            <ArrowRight />
                        </button>
                    </li>
                ))}
            </ul>
        </div>
    );
}

function ConnectionCard({
  id,
  revision,
  onRefresh,
}: {
  id: string;
  revision: number;
  onRefresh: () => void;
}) {
  const connection = useApi<Connection>(
    `/bank-connections/${encodeURIComponent(id)}`,
    revision,
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [report, setReport] = useState<SyncReport | null>(null);
  async function sync() {
    if (busy) return;
    setBusy(true);
    setError("");
    setReport(null);
    try {
      setReport(
        await post<SyncReport>(
          `/bank-connections/${encodeURIComponent(id)}/sync`,
        ),
      );
      onRefresh();
    } catch (e) {
      setError(errorMessage(e));
      onRefresh();
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="panel connection-card">
      {connection.loading ? (
        <Loading />
      ) : connection.error ? (
        <Notice warning>{connection.error}</Notice>
      ) : (
        connection.data && (
          <>
            <div className="connection-top">
              <div className="bank-connect">
                <span className="bank-icon">
                  <Building2 />
                </span>
                <div>
                  <h2>{bankName(connection.data.bank_code)}</h2>
                  <span>Open Banking</span>
                </div>
              </div>
              <Status value={connection.data.status} />
            </div>
            <dl className="details">
              <div>
                <dt>Последняя синхронизация</dt>
                <dd>{date(connection.data.last_synced_at, true)}</dd>
              </div>
              <div>
                <dt>Подключение</dt>
                <dd className="break muted-id">{id}</dd>
              </div>
            </dl>
            <button
              className="button secondary"
              onClick={sync}
              disabled={busy || connection.data.status === "disconnected"}
            >
              <RefreshCw className={busy ? "spin" : ""} />
              {busy ? "Синхронизация…" : "Синхронизировать"}
            </button>
          </>
        )
      )}
      {error && <Notice warning>{error}</Notice>}
      {report && (
        <div className="sync-result" role="status">
          <h3>Синхронизация завершена</h3>
          <p>
            Счетов: {report.accounts_synced} · новых операций:{" "}
            {report.transactions_imported} · обновлено:{" "}
            {report.transactions_updated} · пропущено:{" "}
            {report.transactions_skipped}
          </p>
          {report.pending_recheck_incomplete && (
            <Notice warning>
              Перепроверка старых ожидающих операций не завершена. Они
              сохраняются в истории и будут проверяться при следующих
              синхронизациях.
            </Notice>
          )}
          {report.transactions_conflicted > 0 && (
            <Notice warning>
              <strong>
                Конфликтов статуса: {report.transactions_conflicted}
              </strong>
              <p>
                Сохранены проведённые операции. Банк прислал противоречащий
                статус.
              </p>
              {!!report.status_conflicts?.length && (
                <ul className="row-errors">
                  {report.status_conflicts.map((c, i) => (
                    <li key={i}>
                      <span className="break">Операция {c.transaction_id}</span>
                      : сохранено «{statusLabel(c.stored_status)}», от банка «
                      {statusLabel(c.bank_status)}»
                    </li>
                  ))}
                </ul>
              )}
            </Notice>
          )}
        </div>
      )}
    </section>
  );
}

export default function Connections({
  ids,
  revision,
  onRefresh,
  onConnect,
}: {
  ids: string[];
  revision: number;
  onRefresh: () => void;
  onConnect: () => void;
}) {
  return (
    <>
      <PanelHeading
        title="Подключённые банки"
        note="Обновление счетов, остатков и статусов операций"
        action={
          <button className="button primary" onClick={onConnect}>
            Подключить банк <ArrowRight />
          </button>
        }
      />
      {ids.length ? (
        <div className="connections-grid">
          {ids.map((id) => (
            <ConnectionCard
              key={id}
              id={id}
              revision={revision}
              onRefresh={onRefresh}
            />
          ))}
        </div>
      ) : (
        <section className="panel">
          <Empty title="Банк ещё не подключён">
            Подключите Mock Bank, чтобы получить счета текущего пользователя
          </Empty>
        </section>
      )}
      <p className="data-footnote">
        Здесь показаны подключения найденных счетов и созданные в этой сессии.
        Повторное подключение Mock Bank вернёт существующее подключение.
      </p>
    </>
  );
}
