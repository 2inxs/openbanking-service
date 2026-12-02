import { useState, type FormEvent } from "react";
import { FileSpreadsheet, Upload, X } from "lucide-react";
import {
  ApiError,
  errorMessage,
  request,
  type Account,
  type ImportReport,
  type RowError,
} from "./api";
import { accountName, importFileError } from "./format";
import { Empty, Notice } from "./components";

export default function ImportForm({
  accounts,
  selected,
  onImported,
  onConnect,
}: {
  accounts: Account[];
  selected: string;
  onImported: () => void;
  onConnect: () => void;
}) {
  const [chosenAccount, setAccount] = useState(selected);
  const account = accounts.some((a) => a.id === chosenAccount)
    ? chosenAccount
    : accounts[0]?.id || "";
  const [file, setFile] = useState<File>();
  const [encoding, setEncoding] = useState("utf-8");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [rows, setRows] = useState<RowError[]>([]);
  const [report, setReport] = useState<ImportReport | null>(null);
  function choose(file?: File) {
    setFile(file);
    setError("");
    setRows([]);
    setReport(null);
    if (file && /\.xlsx$/i.test(file.name)) setEncoding("utf-8");
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    setError("");
    setRows([]);
    setReport(null);
    const invalid = importFileError(file, encoding);
    if (invalid || !account) {
      setError(invalid || "Выберите счёт");
      return;
    }
    const data = new FormData();
    data.set("account_id", account);
    data.set("file", file!);
    data.set("encoding", encoding);
    setBusy(true);
    try {
      setReport(
        await request<ImportReport>("/statements/import", {
          method: "POST",
          body: data,
        }),
      );
      onImported();
    } catch (error) {
      setError(errorMessage(error));
      if (error instanceof ApiError) setRows(error.rowErrors || []);
    } finally {
      setBusy(false);
    }
  }
  if (!accounts.length)
    return (
      <Empty
        title="Сначала нужен счёт"
        action={
          <button className="button primary" onClick={onConnect}>
            Подключить банк
          </button>
        }
      >
        Выписка загружается в существующий счёт. Подключите банк и
        синхронизируйте счета.
      </Empty>
    );
  return (
    <form className="import-form" onSubmit={submit}>
      <label>
        Счёт для импорта
        <select
          required
          value={account}
          onChange={(e) => {
            setAccount(e.target.value);
            setReport(null);
            setError("");
            setRows([]);
          }}
          disabled={busy}
        >
          {accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {accountName(a)} · {a.currency} · {a.number.slice(-4)}
            </option>
          ))}
        </select>
      </label>
      <label
        className={`dropzone ${file ? "has-file" : ""}`}
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault();
          if (!busy) {
            if (e.dataTransfer.files.length > 1) setError("Выберите один файл");
            else choose(e.dataTransfer.files[0]);
          }
        }}
      >
        <input
          type="file"
          aria-label="Файл выписки"
          accept=".csv,.xlsx"
          disabled={busy}
          onChange={(e) => {
            choose(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
        <span className="upload-symbol">
          <FileSpreadsheet aria-hidden="true" />
        </span>
        <strong>{file ? file.name : "Перетащите выписку сюда"}</strong>
        <span>
          {file
            ? `${(file.size / 1024).toFixed(1)} КБ · нажмите, чтобы заменить`
            : "или выберите файл на компьютере"}
        </span>
        <small>CSV или XLSX · до 10 МБ · до 100 000 строк</small>
      </label>
      {file && !busy && (
        <button
          className="text-button remove-file"
          type="button"
          onClick={() => choose()}
        >
          Убрать файл <X />
        </button>
      )}
      <label>
        Кодировка CSV
        <select
          value={encoding}
          disabled={busy || (!!file && /\.xlsx$/i.test(file.name))}
          onChange={(e) => setEncoding(e.target.value)}
        >
          <option value="utf-8">UTF-8</option>
          <option value="windows-1251">Windows-1251</option>
        </select>
      </label>
      <p className="help-text">
        Номер счёта и валюта в файле должны совпадать с выбранным счётом.
        Повторно загруженные операции будут пропущены.
      </p>
      {error && (
        <Notice warning>
          <strong>Не удалось завершить запрос</strong>
          <p>{error}</p>
          {rows.length > 0 && (
            <ul className="row-errors">
              {rows.map((r, i) => (
                <li key={`${r.row}-${i}`}>
                  Строка {r.row}: {r.message}
                </li>
              ))}
            </ul>
          )}
        </Notice>
      )}
      {report && (
        <div className="import-result" role="status">
          <strong>Выписка загружена</strong>
          <dl>
            <div>
              <dt>Добавлено</dt>
              <dd>{report.imported_count}</dd>
            </div>
            <div>
              <dt>Пропущено</dt>
              <dd>{report.skipped_count}</dd>
            </div>
            <div>
              <dt>Ошибок</dt>
              <dd>{report.error_count}</dd>
            </div>
          </dl>
          <small>ID импорта: {report.import_id}</small>
        </div>
      )}
      <button
        className="button primary full"
        type="submit"
        disabled={busy || !file}
      >
        {busy ? "Загружаем выписку…" : "Загрузить выписку"}
        <Upload />
      </button>
    </form>
  );
}
