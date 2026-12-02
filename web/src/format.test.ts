import { describe, expect, it } from "vitest";
import { importFileError, money, periodBounds } from "./format";
import { transactionQuery } from "./api";

describe("Финансовые значения и периоды", () => {
  it("сохраняет точность длинных денежных строк и отличает неизвестный остаток от нуля", () => {
    expect(money("9007199254740993.01")).toBe(
      "9\u00a0007\u00a0199\u00a0254\u00a0740\u00a0993,01\u00a0₽",
    );
    expect(money(null)).toBe("Нет данных");
    expect(money("0")).toBe("0,00\u00a0₽");
    expect(money("-120.5", "USD", true)).toBe("−120,50\u00a0$");
    expect(money("90.12345")).toBe("90,12345\u00a0₽");
    expect(money("-0.00", "RUB", true)).toBe("0,00\u00a0₽");
    expect(money("120.5000")).toBe("120,50\u00a0₽");
    expect(money("120.5001")).toBe("120,5001\u00a0₽");
  });
  it("передаёт конец выбранного дня как исключающую границу по Москве", () => {
    expect(periodBounds("2026-11-30", "2026-12-01")).toEqual({
      from: "2026-11-30T00:00:00+03:00",
      to: "2026-12-01T21:00:00.000Z",
    });
    expect(periodBounds("2024-02-29", "2024-02-29").to).toBe(
      "2024-02-29T21:00:00.000Z",
    );
  });
  it("кодирует непрозрачный курсор и сохраняет фильтры следующей страницы", () => {
    const url = new URL(
      transactionQuery("account", "a", "b", "pending", "x+/=?&"),
      "http://local",
    );
    expect(url.searchParams.get("cursor")).toBe("x+/=?&");
    expect(url.searchParams.get("status")).toBe("pending");
    expect(url.searchParams.get("account_id")).toBe("account");
  });
  it("не отправляет неподдерживаемые, пустые, большие файлы и неверную кодировку XLSX", () => {
    expect(importFileError(undefined, "utf-8")).toBeTruthy();
    expect(importFileError(new File(["x"], "bank.pdf"), "utf-8")).toBeTruthy();
    expect(importFileError(new File([], "bank.csv"), "utf-8")).toBeTruthy();
    expect(
      importFileError(
        new File([new Uint8Array(10 * 1024 * 1024 + 1)], "bank.csv"),
        "utf-8",
      ),
    ).toBeTruthy();
    expect(
      importFileError(new File(["x"], "bank.xlsx"), "windows-1251"),
    ).toBeTruthy();
    expect(
      importFileError(new File(["x"], "bank.CSV"), "windows-1251"),
    ).toBeNull();
  });
});
