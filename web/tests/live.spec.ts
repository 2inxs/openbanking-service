import { expect, test } from "@playwright/test";
import { resolve } from "node:path";

test.skip(
  !process.env.LIVE_STACK_URL,
  "Requires a separate, empty Docker demo stack",
);

test("реальный Compose: подключение, синхронизация, операции и импорт через Nginx", async ({
  page,
}) => {
  test.setTimeout(90_000);
  await page.goto("/");
  await expect(page.getByText("Все ваши счета начнутся здесь")).toBeVisible();
  await page
    .getByRole("button", { name: "Подключить Mock Bank", exact: true })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Подключить Mock Bank", exact: true })
    .click();
  await page
    .getByRole("button", { name: "Синхронизировать", exact: true })
    .click();
  await expect(
    page.getByText("Синхронизация завершена", { exact: true }),
  ).toBeVisible({ timeout: 40_000 });
  const response = await page.request.get("/api/v1/accounts");
  expect(response.ok()).toBe(true);
  const { items } = await response.json();
  expect(items).toHaveLength(3);
  const account = items.find(
    (a: { number: string }) => a.number === "40817810000000000001",
  );
  expect(account).toBeTruthy();

  await page.goto("/#transactions");
  await page.getByLabel("Счёт операций").selectOption(account.id);
  await page.getByLabel("Начало периода").fill("2026-11-01");
  await page.getByLabel("Конец периода включительно").fill("2026-11-30");
  await page.getByRole("button", { name: "Применить", exact: true }).click();
  await expect(
    page.getByRole("button", { name: "Зарплата за октябрь", exact: true }),
  ).toBeVisible();

  await page.goto("/#imports");
  await page.getByLabel("Счёт для импорта").selectOption(account.id);
  await page
    .getByLabel("Файл выписки")
    .setInputFiles(
      resolve(
        process.cwd(),
        "../internal/infrastructure/statement/testdata/sample_statement.csv",
      ),
    );
  await page
    .getByRole("button", { name: "Загрузить выписку", exact: true })
    .click();
  await expect(
    page.getByText("Выписка загружена", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "Загрузить выписку", exact: true })
    .click();
  await expect(
    page.getByText("Выписка загружена", { exact: true }),
  ).toBeVisible();
  const health = await page.request.get("/api/v1/health");
  expect(health.ok()).toBe(true);
});
