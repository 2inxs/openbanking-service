import { expect, test, type Page } from "@playwright/test";
import { accounts, mockAPI } from "./fixtures";

async function navigate(page: Page, name: string) {
  if (await page.getByRole("button", { name: "Открыть меню" }).isVisible())
    await page.getByRole("button", { name: "Открыть меню" }).click();
  await page
    .getByRole("navigation")
    .getByRole("link", { name, exact: true })
    .click();
}
test.beforeEach(async ({ page }) => {
  await mockAPI(page);
});

test("обзор, точные суммы, адаптивность и детали операции", async ({
  page,
}, info) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
  await expect(
    page.getByText("987\u00a0350,50\u00a0₽", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Зарплата", exact: true }),
  ).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  if (process.env.RENDER_PREVIEW === info.project.name)
    await page.screenshot({
      path: `test-results/overview-${info.project.name}.png`,
      fullPage: true,
    });
  await page
    .getByRole("button", { name: "Кофейня на углу", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(
    page.getByText("Операция ожидает подтверждения банка", { exact: false }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).not.toBeVisible();
  expect(errors).toEqual([]);
});

test("компактный обзор оставляет историю операций в первом экране на ноутбуке", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto("/");
  await expect(
    page.getByRole("button", { name: "Зарплата", exact: true }),
  ).toBeVisible();
  const heading = await page
    .getByRole("heading", { name: "Последние операции", exact: true })
    .boundingBox();
  expect(heading!.y + heading!.height).toBeLessThan(614);
});

test("курсорная пагинация и сброс при смене счёта или статуса", async ({
  page,
}) => {
  await page.goto("/#transactions");
  await expect(
    page.getByRole("button", { name: "Зарплата", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Показать ещё", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Следующая страница", exact: true }),
  ).toBeVisible();
  const req = page.waitForRequest(
    (r) =>
      r.url().includes("/transactions?") &&
      new URL(r.url()).searchParams.get("status") === "pending",
  );
  await page.getByRole("button", { name: "В ожидании", exact: true }).click();
  const filtered = await req;
  expect(new URL(filtered.url()).searchParams.has("cursor")).toBe(false);
  await expect(
    page.getByRole("button", { name: "Зарплата", exact: true }),
  ).not.toBeVisible();
  await expect(
    page.getByRole("button", { name: "Кофейня на углу", exact: true }),
  ).toBeVisible();
  await page
    .getByRole("combobox", { name: "Счёт операций" })
    .selectOption(accounts[1].id);
  await expect(page.getByText("За этот период операций нет")).toBeVisible();
});

test("период передаётся по Москве и применяется явно", async ({ page }) => {
  await page.goto("/");
  await page.getByLabel("Начало периода").fill("2026-11-30");
  await page.getByLabel("Конец периода включительно").fill("2026-12-01");
  await expect(
    page.getByText("изменения периода ещё не применены", { exact: false }),
  ).toBeVisible();
  const req = page.waitForRequest(
    (r) =>
      r.url().includes("/analytics/summary") &&
      new URL(r.url()).searchParams.get("from") === "2026-11-30T00:00:00+03:00",
  );
  await page.getByRole("button", { name: "Применить", exact: true }).click();
  expect(new URL((await req).url()).searchParams.get("to")).toBe(
    "2026-12-01T21:00:00.000Z",
  );
});

test("multipart-импорт, сохранение отчёта после обновления и ошибки строк", async ({
  page,
}) => {
  await page.goto("/#imports");
  await page.getByLabel("Файл выписки").setInputFiles({
    name: "statement.csv",
    mimeType: "text/csv",
    buffer: Buffer.from(
      "account_number;booked_at;amount;currency;external_id;description;counterparty\n",
    ),
  });
  const req = page.waitForRequest((r) =>
    r.url().endsWith("/statements/import"),
  );
  await page
    .getByRole("button", { name: "Загрузить выписку", exact: true })
    .click();
  const upload = await req;
  expect(upload.headers()["content-type"]).toContain(
    "multipart/form-data; boundary=",
  );
  expect(upload.postDataBuffer()?.toString()).toContain(accounts[0].id);
  await expect(
    page.getByText("Выписка загружена", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText("ID импорта: import-test")).toBeVisible();
  await page.route("**/api/v1/statements/import", (route) =>
    route.fulfill({
      status: 400,
      json: {
        code: "statement.validation_failed",
        message: "Некорректная сумма",
        row_errors: [{ row: 3, message: "Сумма должна быть числом" }],
      },
    }),
  );
  await page
    .getByRole("button", { name: "Загрузить выписку", exact: true })
    .click();
  await expect(
    page.getByText("Строка 3: Сумма должна быть числом"),
  ).toBeVisible();
});

test("синхронизация показывает частичный результат и противоречия банка", async ({
  page,
}) => {
  await page.goto("/#connections");
  await page
    .getByRole("button", { name: "Синхронизировать", exact: true })
    .click();
  await expect(
    page.getByText("Синхронизация завершена", { exact: true }),
  ).toBeVisible();
  await expect(page.getByText("Конфликтов статуса: 1")).toBeVisible();
  await expect(
    page.getByText("Перепроверка старых ожидающих операций не завершена.", {
      exact: false,
    }),
  ).toBeVisible();
});

test("подключение существующего банка и навигация с клавиатуры", async ({
  page,
}) => {
  await page.goto("/");
  await navigate(page, "Счета");
  await page
    .getByRole("button", { name: "Подключить банк", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page
    .getByRole("button", { name: "Подключить Mock Bank", exact: true })
    .click();
  await expect(page.getByRole("dialog")).not.toBeVisible();
  await expect(
    page.getByRole("button", { name: "Синхронизировать", exact: true }),
  ).toBeVisible();
  await navigate(page, "Курсы валют");
  await expect(
    page.getByRole("heading", { name: "USD", exact: true }),
  ).toBeVisible();
  await page.getByLabel("Дата курса").fill("2026-11-20");
  await page
    .getByRole("button", { name: "Показать курсы", exact: true })
    .click();
  await expect(page.getByText("Курс действует с 20 нояб. 2026 г.")).toHaveCount(
    3,
  );
});

test("ошибка API и пустой аккаунт не подменяются фиктивными балансами", async ({
  page,
}) => {
  await page.route("**/api/v1/accounts?*", (route) =>
    route.fulfill({ status: 503, json: { message: "База недоступна" } }),
  );
  await page.goto("/");
  await expect(
    page.getByText("Не удалось получить счета", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("987\u00a0350,50\u00a0₽", { exact: true }),
  ).not.toBeVisible();
  await page.route("**/api/v1/accounts?*", (route) =>
    route.fulfill({ json: { items: [] } }),
  );
  await page.getByRole("button", { name: "Обновить данные" }).click();
  await expect(page.getByText("Все ваши счета начнутся здесь")).toBeVisible();
});
