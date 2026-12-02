import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, request } from "./api";

afterEach(() => vi.unstubAllGlobals());
describe("HTTP-клиент", () => {
  it("сохраняет код ошибки и ошибки строк от API", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            code: "statement.validation_failed",
            message: "Некорректная выписка",
            row_errors: [{ row: 3, message: "Сумма" }],
          }),
          { status: 400 },
        ),
      ),
    );
    await expect(request("/statements/import")).rejects.toMatchObject({
      status: 400,
      code: "statement.validation_failed",
      rowErrors: [{ row: 3, message: "Сумма" }],
    });
  });
  it("не принимает HTML прокси за успешный ответ API", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(new Response("<html>fallback</html>")),
    );
    await expect(request("/accounts")).rejects.toBeInstanceOf(ApiError);
  });
  it("не ставит JSON Content-Type для multipart и передаёт отмену запроса", async () => {
    const fetch = vi.fn(async (_url, init) => {
      expect(init.headers).not.toHaveProperty("Content-Type");
      expect(init.signal.aborted).toBe(true);
      throw new DOMException("Aborted", "AbortError");
    });
    vi.stubGlobal("fetch", fetch);
    const signal = AbortSignal.abort();
    await expect(
      request("/statements/import", {
        method: "POST",
        body: new FormData(),
        signal,
      }),
    ).rejects.toMatchObject({ name: "AbortError" });
  });
});
