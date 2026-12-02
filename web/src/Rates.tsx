import { useState } from "react";
import { ArrowRight } from "lucide-react";
import type { Rate } from "./api";
import { useApi } from "./hooks";
import { date, day, money } from "./format";
import { Loading, Notice } from "./components";

function RateCard({
  currency,
  target,
  revision,
}: {
  currency: string;
  target: string;
  revision: number;
}) {
  const rate = useApi<Rate>(
    `/rates/${currency}${target ? `?date=${target}` : ""}`,
    revision,
  );
  return (
    <section className="panel rate-card">
      <div>
        <span className="currency-sign">
          {{ USD: "$", EUR: "€", CNY: "¥" }[currency]}
        </span>
        <div>
          <h2>{currency}</h2>
          <span>
            {
              { USD: "Доллар США", EUR: "Евро", CNY: "Китайский юань" }[
                currency
              ]
            }
          </span>
        </div>
      </div>
      {rate.loading ? (
        <Loading />
      ) : rate.error ? (
        <Notice warning>{rate.error}</Notice>
      ) : (
        rate.data && (
          <>
            <strong>
              1 {rate.data.currency_code} <ArrowRight />{" "}
              {money(rate.data.rub_per_unit)}
            </strong>
            <p>Курс действует с {date(rate.data.rate_date)}</p>
          </>
        )
      )}
    </section>
  );
}
export default function Rates({ revision }: { revision: number }) {
  const [draft, setDraft] = useState("");
  const [target, setTarget] = useState("");
  const [localRevision, setLocalRevision] = useState(0);
  return (
    <>
      <form
        className="panel rate-controls"
        onSubmit={(e) => {
          e.preventDefault();
          setTarget(draft);
          setLocalRevision((n) => n + 1);
        }}
      >
        <label>
          Дата курса
          <input
            type="date"
            aria-label="Дата курса"
            value={draft}
            max={day(new Date())}
            onChange={(e) => setDraft(e.target.value)}
          />
        </label>
        <button className="button secondary" type="submit">
          Показать курсы <ArrowRight />
        </button>
        <span>Без даты — последний доступный курс</span>
      </form>
      <div className="rates-grid">
        {["USD", "EUR", "CNY"].map((c) => (
          <RateCard
            key={c}
            currency={c}
            target={target}
            revision={revision + localRevision}
          />
        ))}
      </div>
      <section className="rate-explanation">
        <h2>Напрямую от Банка России</h2>
        <p>
          Показана стоимость одной единицы валюты в рублях. В выходные и
          праздники дата действующего курса может отличаться от выбранной даты.
        </p>
        <p>
          В аналитике сервис использует курсы на даты операций и остатков.
          Текущий курс на этой странице не пересчитывает историю.
        </p>
      </section>
    </>
  );
}
