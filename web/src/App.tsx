import { useEffect, useState } from "react";
import {
  ArrowLeftRight,
  ArrowRight,
  Building2,
  ChevronRight,
  Coins,
  FileUp,
  LayoutDashboard,
  Menu,
  Plus,
  RefreshCw,
  Upload,
  Wallet,
  X,
} from "lucide-react";
import type { Account, Connection } from "./api";
import {
  accountName,
  bankName,
  date,
  initialPeriod,
  money,
  periodBounds,
} from "./format";
import { useApi } from "./hooks";
import { Empty, Loading, Modal, Notice, Status } from "./components";
import Dashboard from "./Dashboard";
import Ledger from "./Ledger";
import ImportForm from "./ImportForm";
import Connections, { ConnectForm } from "./Connections";
import Rates from "./Rates";

const navigation = [
  {
    id: "overview",
    name: "Обзор",
    icon: LayoutDashboard,
    title: "Обзор финансов",
    description: "Счета и движения денег в одном месте",
  },
  {
    id: "accounts",
    name: "Счета",
    icon: Wallet,
    title: "Ваши счета",
    description: "Реквизиты и последние доступные остатки",
  },
  {
    id: "transactions",
    name: "Операции",
    icon: ArrowLeftRight,
    title: "Операции",
    description: "История из банка и загруженных выписок",
  },
  {
    id: "imports",
    name: "Выписки",
    icon: FileUp,
    title: "Загрузка выписки",
    description: "Добавьте операции из CSV или XLSX в существующий счёт",
  },
  {
    id: "connections",
    name: "Банки",
    icon: Building2,
    title: "Банки",
    description: "Подключения и синхронизация данных",
  },
  {
    id: "rates",
    name: "Курсы валют",
    icon: Coins,
    title: "Курсы валют",
    description: "Официальные курсы Банка России",
  },
];
const currentPage = () =>
  navigation.some((p) => p.id === location.hash.slice(1))
    ? location.hash.slice(1)
    : "overview";

export default function App() {
  const [page, setPage] = useState(currentPage);
  const [menu, setMenu] = useState(false);
  const [modal, setModal] = useState<"import" | "connect" | null>(null);
  const [revision, setRevision] = useState(0);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [selected, setSelected] = useState("");
  const [created, setCreated] = useState<string[]>([]);
  const [archived, setArchived] = useState(false);
  const [currency, setCurrency] = useState("RUB");
  const [period, setPeriod] = useState(initialPeriod);
  const [draftPeriod, setDraftPeriod] = useState(initialPeriod);
  const [periodError, setPeriodError] = useState("");
  const accountResource = useApi<{ items: Account[] }>(
    `/accounts?include_archived=${archived}`,
    revision,
  );
  const health = useApi<{ status: string }>("/health", revision);
  const title = navigation.find((n) => n.id === page)!;
  const { from, to } = periodBounds(period.start, period.end);
  const refresh = () => setRevision((n) => n + 1);
  const connectionIDs = [
    ...new Set([
      ...accounts
        .map((a) => a.connection_id)
        .filter((id): id is string => !!id),
      ...created,
    ]),
  ];
  useEffect(() => {
    function onHash() {
      setPage(currentPage());
      setMenu(false);
    }
    addEventListener("hashchange", onHash);
    return () => removeEventListener("hashchange", onHash);
  }, []);
  useEffect(() => {
    if (accountResource.data) {
      setAccounts(accountResource.data.items);
      setLoaded(true);
      setSelected((old) =>
        accountResource.data!.items.some((a) => a.id === old)
          ? old
          : accountResource.data!.items[0]?.id || "",
      );
    }
  }, [accountResource.data]);
  function navigate(id: string) {
    location.hash = id;
    setPage(id);
    setMenu(false);
  }
  function onAccount(id: string) {
    setSelected(id);
    navigate("transactions");
  }
  function connected(c: Connection) {
    setCreated((old) => [...new Set([...old, c.id])]);
    setModal(null);
    navigate("connections");
    refresh();
  }
  const ledger = (
    <Ledger
      accounts={accounts}
      selected={selected}
      onSelect={setSelected}
      from={from}
      to={to}
      revision={revision}
      compact={page === "overview"}
      onAll={() => navigate("transactions")}
    />
  );
  return (
    <div className="app-shell">
      <a
        className="skip-link"
        href="#main"
        onClick={(e) => {
          e.preventDefault();
          document.getElementById("main")?.focus();
        }}
      >
        Перейти к содержимому
      </a>
      <aside
        className={`sidebar ${menu ? "is-open" : ""}`}
        aria-label="Главная навигация"
      >
        <a
          href="#overview"
          className="brand"
          onClick={() => navigate("overview")}
        >
          <span className="brand-mark" aria-hidden="true">
            <i />
            <i />
          </span>
          <span>
            OpenBanking<small>Service</small>
          </span>
        </a>
        <button
          className="mobile-close icon-button"
          aria-label="Закрыть меню"
          onClick={() => setMenu(false)}
        >
          <X />
        </button>
        <div className="workspace">
          <span className="workspace-icon">
            <Building2 aria-hidden="true" />
          </span>
          <div>
            <strong>Личные финансы</strong>
            <span>Демо-пространство</span>
          </div>
        </div>
        <div className="nav-caption">Рабочее пространство</div>
        <nav>
          {navigation.map((n) => (
            <a
              key={n.id}
              href={`#${n.id}`}
              aria-current={page === n.id ? "page" : undefined}
              onClick={() => navigate(n.id)}
            >
              <n.icon aria-hidden="true" />
              <span>{n.name}</span>
              {page === n.id && (
                <ChevronRight className="nav-arrow" aria-hidden="true" />
              )}
            </a>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="sidebar-note">
            <span className="note-line" />
            <p>
              Все счета.
              <br />
              <strong>Одна картина.</strong>
            </p>
            <span>Open Banking · Выписки · Курсы ЦБ</span>
          </div>
          <div className="demo-note">
            <span className="demo-dot" />
            Демонстрационный режим
          </div>
          <small>Пользователь задан на стороне сервиса</small>
        </div>
      </aside>
      {menu && (
        <button
          className="menu-backdrop"
          aria-label="Закрыть меню"
          onClick={() => setMenu(false)}
        />
      )}
      <div className="main-shell">
        <header className="topbar">
          <div>
            <button
              className="mobile-menu icon-button"
              onClick={() => setMenu(!menu)}
              aria-label="Открыть меню"
              aria-expanded={menu}
            >
              <Menu />
            </button>
            <span>Рабочее пространство</span>
            <ChevronRight aria-hidden="true" />
            <strong>{title.name}</strong>
          </div>
          <div className={`api-status ${health.error ? "offline" : ""}`}>
            <span />
            {health.loading
              ? "Проверяем API"
              : health.error
                ? "API недоступен"
                : "Сервис доступен"}
          </div>
        </header>
        <main id="main" tabIndex={-1}>
          <header className="page-heading">
            <div>
              <h1>{title.title}</h1>
              <p>{title.description}</p>
            </div>
            <div className="heading-actions">
              <button
                className="icon-button refresh-button"
                onClick={refresh}
                disabled={accountResource.loading}
                aria-label="Обновить данные"
              >
                <RefreshCw className={accountResource.loading ? "spin" : ""} />
              </button>
              {["overview", "accounts", "transactions"].includes(page) && (
                <button
                  className="button primary"
                  onClick={() => setModal("import")}
                >
                  <Upload />
                  Загрузить выписку
                </button>
              )}
            </div>
          </header>
          {accountResource.error && (
            <Notice warning>
              {accountResource.error}
              {loaded && (
                <p>
                  Показаны ранее полученные данные счетов. Обновите их перед
                  дальнейшей работой.
                </p>
              )}
              <button className="text-button" onClick={refresh}>
                Повторить запрос <RefreshCw />
              </button>
            </Notice>
          )}
          {["overview", "transactions"].includes(page) && (
            <div className="period-toolbar">
              <form
                className="period-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  const a = Date.parse(draftPeriod.start);
                  const b = Date.parse(draftPeriod.end);
                  if (
                    !Number.isFinite(a) ||
                    !Number.isFinite(b) ||
                    a > b ||
                    b - a >= 366 * 86_400_000
                  ) {
                    setPeriodError("Выберите период от 1 до 366 дней");
                    return;
                  }
                  setPeriodError("");
                  setPeriod({ ...draftPeriod });
                }}
              >
                <label>
                  <span>С</span>
                  <input
                    aria-label="Начало периода"
                    type="date"
                    required
                    value={draftPeriod.start}
                    onChange={(e) =>
                      setDraftPeriod((p) => ({ ...p, start: e.target.value }))
                    }
                  />
                </label>
                <span className="date-divider">—</span>
                <label>
                  <span>По</span>
                  <input
                    aria-label="Конец периода включительно"
                    type="date"
                    required
                    value={draftPeriod.end}
                    onChange={(e) =>
                      setDraftPeriod((p) => ({ ...p, end: e.target.value }))
                    }
                  />
                </label>
                <button type="submit" className="button secondary">
                  Применить
                </button>
              </form>
              {page === "overview" && (
                <label className="report-currency">
                  Валюта сводки
                  <select
                    aria-label="Валюта сводки"
                    value={currency}
                    onChange={(e) => setCurrency(e.target.value)}
                  >
                    {["RUB", "USD", "EUR", "CNY"].map((c) => (
                      <option key={c}>{c}</option>
                    ))}
                  </select>
                </label>
              )}
            </div>
          )}
          {periodError && ["overview", "transactions"].includes(page) && (
            <Notice warning>{periodError}</Notice>
          )}
          {["overview", "transactions"].includes(page) && (
            <p className="data-footnote">
              Период: {date(period.start)} — {date(period.end)}, включительно
              {(draftPeriod.start !== period.start ||
                draftPeriod.end !== period.end) &&
                " · изменения периода ещё не применены"}
            </p>
          )}
          {!loaded && !accountResource.error ? (
            <Loading text="Получаем ваши счета" />
          ) : !loaded && accountResource.error && page !== "rates" ? (
            <section className="panel">
              <Empty
                title="Не удалось получить счета"
                action={
                  <button className="button secondary" onClick={refresh}>
                    Повторить запрос
                  </button>
                }
              >
                Проверьте подключение к API. Данные не подменяются
                демонстрационными.
              </Empty>
            </section>
          ) : (
            <>
              {page === "overview" && (
                <>
                  <Dashboard
                    accounts={accounts}
                    from={from}
                    to={to}
                    currency={currency}
                    revision={revision}
                    onAccount={onAccount}
                    onConnect={() => setModal("connect")}
                  />
                  {!!accounts.length && ledger}
                </>
              )}
              {page === "transactions" && ledger}
              {page === "accounts" && (
                <>
                  <div className="accounts-toolbar">
                    <label className="checkbox-label">
                      <input
                        type="checkbox"
                        checked={archived}
                        onChange={(e) => setArchived(e.target.checked)}
                      />
                      Показать архивные счета
                    </label>
                    <button
                      className="button secondary"
                      onClick={() => setModal("connect")}
                    >
                      <Plus />
                      Подключить банк
                    </button>
                  </div>
                  {accounts.length ? (
                    <div className="accounts-grid">
                      {accounts.map((a) => (
                        <section className="panel account-card" key={a.id}>
                          <div className="account-card-top">
                            <span className="bank-icon">
                              <Building2 />
                            </span>
                            <Status value={a.status} />
                          </div>
                          <div className="account-bank">
                            {bankName(a.bank_code)} · {a.currency}
                          </div>
                          <h2>{accountName(a)}</h2>
                          <strong className="account-amount">
                            {money(a.balance, a.currency)}
                          </strong>
                          <p className="account-date">
                            Остаток:{" "}
                            {a.balance_as_of
                              ? date(a.balance_as_of, true)
                              : "не получен"}
                          </p>
                          <dl className="details">
                            <div>
                              <dt>Номер счёта</dt>
                              <dd className="account-number">
                                {a.number || "Не указан"}
                              </dd>
                            </div>
                          </dl>
                          <button
                            className="text-button"
                            onClick={() => onAccount(a.id)}
                          >
                            Операции по счёту <ArrowRight />
                          </button>
                        </section>
                      ))}
                    </div>
                  ) : (
                    <section className="panel">
                      <Empty title="Счетов пока нет">
                        Подключите Mock Bank и запустите синхронизацию
                      </Empty>
                    </section>
                  )}
                </>
              )}
              {page === "imports" && (
                <div className="import-page">
                  <section className="panel import-panel">
                    <h2>Новая выписка</h2>
                    <ImportForm
                      accounts={accounts}
                      selected={selected}
                      onImported={refresh}
                      onConnect={() => setModal("connect")}
                    />
                  </section>
                  <aside className="import-guide">
                    <span className="guide-number">01 — 03</span>
                    <h2>
                      Из файла
                      <br />в историю операций
                    </h2>
                    <ol>
                      <li>
                        <strong>Выберите счёт</strong>
                        <p>
                          Операции попадут в его историю. Номер и валюта в
                          выписке должны совпадать.
                        </p>
                      </li>
                      <li>
                        <strong>Проверьте формат</strong>
                        <p>
                          Для CSV нужен разделитель «;». XLSX использует тот же
                          набор колонок.
                        </p>
                      </li>
                      <li>
                        <strong>Загрузите выписку</strong>
                        <p>
                          Сервис проверит файл целиком. Если найдётся ошибка,
                          новые операции не сохранятся.
                        </p>
                      </li>
                    </ol>
                    <details>
                      <summary>Какие колонки нужны</summary>
                      <code>
                        account_number;booked_at;amount;currency;external_id;description;counterparty
                      </code>
                      <p>
                        Дата — RFC3339, например 2026-12-01T10:00:00+03:00.
                        Сумма — с точкой, расход — с минусом. XLSX: строковый
                        заголовок и значения в соответствующих колонках.
                      </p>
                    </details>
                  </aside>
                </div>
              )}
              {page === "connections" && (
                <Connections
                  ids={connectionIDs}
                  revision={revision}
                  onRefresh={refresh}
                  onConnect={() => setModal("connect")}
                />
              )}
              {page === "rates" && <Rates revision={revision} />}
            </>
          )}
          <footer className="page-footer">
            <span>OpenBanking Service</span>
            <span>Данные вашего сервиса · время по Москве</span>
          </footer>
        </main>
      </div>
      {modal && (
        <Modal
          title={modal === "import" ? "Загрузить выписку" : "Подключить банк"}
          onClose={() => setModal(null)}
        >
          {modal === "import" ? (
            <ImportForm
              accounts={accounts}
              selected={selected}
              onImported={refresh}
              onConnect={() => setModal("connect")}
            />
          ) : (
            <ConnectForm onConnected={connected} />
          )}
        </Modal>
      )}
    </div>
  );
}
