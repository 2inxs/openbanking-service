const symbols: Record<string, string> = {
  RUB: "₽",
  USD: "$",
  EUR: "€",
  JPY: "¥",
};
export function money(
  value: string | null | undefined,
  currency = "RUB",
  signed = false,
) {
  if (value == null) return "Нет данных";
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value);
  if (!match) return `${value} ${currency}`;
  const [, minus, integer, fraction = ""] = match;
  const zero = !/[1-9]/.test(integer + fraction);
  const sign = zero ? "" : minus ? "−" : signed ? "+" : "";
  return `${sign}${integer.replace(/\B(?=(\d{3})+(?!\d))/g, "\u00a0")},${fraction.replace(/0+$/, "").padEnd(2, "0")}\u00a0${symbols[currency] || currency}`;
}
export const date = (value: string | null | undefined, time = false) =>
  value
    ? new Intl.DateTimeFormat("ru-RU", {
        timeZone: "Europe/Moscow",
        day: "numeric",
        month: "short",
        year: "numeric",
        ...(time ? { hour: "2-digit", minute: "2-digit" } : {}),
      }).format(new Date(value))
    : "Ещё не обновлялся";
export const day = (value: Date) =>
  new Intl.DateTimeFormat("sv-SE", { timeZone: "Europe/Moscow" }).format(value);
export const shortDate = (value: string) =>
  new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow",
    day: "2-digit",
    month: "2-digit",
    year: "2-digit",
  }).format(new Date(value));
export function initialPeriod() {
  const today = day(new Date());
  return { start: `${today.slice(0, 7)}-01`, end: today };
}
export function periodBounds(start: string, end: string) {
  const from = `${start}T00:00:00+03:00`;
  const last = new Date(`${end}T00:00:00+03:00`);
  const to = new Date(last.getTime() + 86_400_000).toISOString();
  return { from, to };
}
export const statusLabel = (status: string) =>
  ({
    booked: "Проведена",
    pending: "В ожидании",
    rejected: "Отклонена",
    active: "Активно",
    error: "Ошибка",
    disconnected: "Отключено",
    closed: "Закрыт",
    completed: "Завершён",
  })[status] || status;
const bankNames: Record<string, string> = {
    mockbank: "Mock Bank",
    northbank: "Северный банк",
};
export const bankName = (code: string) => bankNames[code] ?? code;
export const accountName = (a: { name: string; number: string }) =>
  a.name || `Счёт · ${a.number.slice(-4)}`;
export function importFileError(file: File | undefined, encoding: string) {
  if (!file) return "Выберите файл выписки";
  if (!/\.(csv|xlsx)$/i.test(file.name))
    return "Поддерживаются только файлы CSV и XLSX";
  if (file.size === 0) return "Файл пустой";
  if (file.size > 10 * 1024 * 1024)
    return "Размер файла не должен превышать 10 МБ";
  if (/\.xlsx$/i.test(file.name) && encoding !== "utf-8")
    return "Для XLSX выберите UTF-8";
  return null;
}
