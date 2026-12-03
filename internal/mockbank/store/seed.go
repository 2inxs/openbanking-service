package store

import (
	"fmt"
	"time"

	"github.com/2inxs/openbanking-service/internal/mockbank/model"
)

var msk = time.FixedZone("MSK", 3*60*60)

// День 1 — 1 ноября 2026; день 0 — 31 октября, отрицательные дни — октябрь, 31+ — декабрь.
var seedStart = time.Date(2026, 11, 1, 0, 0, 0, 0, msk)

func at(day, hour, minute int) time.Time {
	return seedStart.AddDate(0, 0, day-1).
		Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

func minor(units, kop int64) int64 {
	return units*100 + kop
}

func SeedDemoData(s *Store) error {
	// Один человек в двух банках: у каждого банка свой ID клиента.
	// cl-001 отдаёт контейнер «Mock Bank», cl-002 — контейнер «Северный банк».
	clients := []model.Client{
		{ID: "cl-001", FullName: "Анна Иванова"},
		{ID: "cl-002", FullName: "Анна Иванова"},
	}

	accounts := []model.Account{
		{
			ID:          "acc-001",
			ClientID:    "cl-001",
			Number:      "40817810000000000001",
			Currency:    "RUB",
			SubType:     model.CurrentAccount,
			Status:      model.Enabled,
			Description: "Основной счёт",
			BalanceKop:  minor(50000, 0),
			Card: &model.Card{
				Scheme:       "VISA",
				MaskedNumber: "4276 **** **** 1234",
				HolderName:   "ANNA IVANOVA",
			},
			OpenedAt: time.Date(2023, 3, 15, 12, 0, 0, 0, msk),
		},
		{
			ID:          "acc-002",
			ClientID:    "cl-001",
			Number:      "40817810000000000002",
			Currency:    "RUB",
			SubType:     model.CreditCard,
			Status:      model.Enabled,
			Description: "Кредитная карта",
			BalanceKop:  0,
			Card: &model.Card{
				Scheme:       "MasterCard",
				MaskedNumber: "5469 **** **** 5678",
				HolderName:   "ANNA IVANOVA",
			},
			OpenedAt: time.Date(2024, 6, 1, 12, 0, 0, 0, msk),
		},
		{
			ID:          "acc-003",
			ClientID:    "cl-001",
			Number:      "42301840000000000003",
			Currency:    "USD",
			SubType:     model.Savings,
			Status:      model.Enabled,
			Description: "Накопительный в долларах",
			BalanceKop:  minor(1200, 0),
			OpenedAt:    time.Date(2025, 1, 20, 12, 0, 0, 0, msk),
		},
		{
			ID:          "acc-004",
			ClientID:    "cl-002",
			Number:      "40817810000000000004",
			Currency:    "RUB",
			SubType:     model.CurrentAccount,
			Status:      model.Enabled,
			Description: "Зарплатный счёт",
			BalanceKop:  minor(20000, 0),
			Card: &model.Card{
				Scheme:       "VISA",
				MaskedNumber: "4279 **** **** 9012",
				HolderName:   "ANNA IVANOVA",
			},
			OpenedAt: time.Date(2022, 9, 10, 12, 0, 0, 0, msk),
		},
		{
			ID:          "acc-005",
			ClientID:    "cl-002",
			Number:      "42301810000000000005",
			Currency:    "RUB",
			SubType:     model.Savings,
			Status:      model.Deleted,
			Description: "Вклад (закрыт)",
			BalanceKop:  minor(3000, 0),
			OpenedAt:    time.Date(2024, 2, 1, 12, 0, 0, 0, msk),
		},
		{
			ID:          "acc-006",
			ClientID:    "cl-002",
			Number:      "40817810000000000006",
			Currency:    "RUB",
			SubType:     model.Savings,
			Status:      model.Enabled,
			Description: "Накопительный счёт",
			BalanceKop:  minor(40_000, 0),
			OpenedAt:    time.Date(2024, 5, 20, 12, 0, 0, 0, msk),
		},
	}
	transactions := []model.Transaction{
		// --- acc-001: Mock Bank, основной счёт (RUB) ---
		{
			ID: "tx-0006", AccountID: "acc-001",
			Amount: minor(890, 0), Direction: model.Debit, Status: model.TransactionPending,
			BookedAt: at(18, 19, 40), ValueAt: at(18, 19, 40),
			Description: "Оплата в аптеке", MerchantName: "Аптека «Здоровье»", MCC: "5912", ByCard: true,
		},
		{
			ID: "tx-0001", AccountID: "acc-001",
			Amount: minor(80_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(5, 10, 0), ValueAt: at(5, 10, 0),
			Description: "Зарплата за октябрь", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0002", AccountID: "acc-001",
			Amount: minor(3_456, 70), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(6, 18, 25), ValueAt: at(6, 18, 25),
			Description: "Покупка продуктов", MerchantName: "Супермаркет «Колос»", MCC: "5411", ByCard: true,
		},
		// Две настоящие одинаковые покупки: одна сумма, магазин и время, но разные ID (требование #14).
		{
			ID: "tx-0004", AccountID: "acc-001",
			Amount: minor(350, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(7, 9, 15), ValueAt: at(7, 9, 15),
			Description: "Оплата в кафе", MerchantName: "Кофейня «Зерно»", MCC: "5814", ByCard: true,
		},
		{
			ID: "tx-0005", AccountID: "acc-001",
			Amount: minor(350, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(7, 9, 15), ValueAt: at(7, 9, 15),
			Description: "Оплата в кафе", MerchantName: "Кофейня «Зерно»", MCC: "5814", ByCard: true,
		},
		{
			ID: "tx-0003", AccountID: "acc-001",
			Amount: minor(612, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(6, 23, 10), ValueAt: at(6, 23, 10),
			Description: "Поездка на такси", MerchantName: "Такси «Быстро»", MCC: "4121", ByCard: true,
		},

		{
			ID: "tx-0015", AccountID: "acc-001",
			Amount: minor(80_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(-26, 10, 0), ValueAt: at(-26, 10, 0),
			Description: "Зарплата за сентябрь", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0016", AccountID: "acc-001",
			Amount: minor(2_890, 40), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-24, 19, 10), ValueAt: at(-24, 19, 10),
			Description: "Покупка продуктов", MerchantName: "Супермаркет «Колос»", MCC: "5411", ByCard: true,
		},
		{
			ID: "tx-0017", AccountID: "acc-001",
			Amount: minor(1_290, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-21, 8, 30), ValueAt: at(-21, 8, 30),
			Description: "Оплата мобильной связи", MerchantName: "Оператор «Связь+»", MCC: "4814", ByCard: false,
		},
		{
			ID: "tx-0018", AccountID: "acc-001",
			Amount: minor(399, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-19, 12, 0), ValueAt: at(-19, 12, 0),
			Description: "Подписка на музыку", MerchantName: "Сервис «Мелодия»", MCC: "5815", ByCard: true,
		},
		{
			ID: "tx-0019", AccountID: "acc-001",
			Amount: minor(15_000, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-11, 13, 0), ValueAt: at(-11, 13, 0),
			Description: "Погашение кредитной карты", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0021", AccountID: "acc-001",
			Amount: minor(1_850, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-6, 20, 40), ValueAt: at(-6, 20, 40),
			Description: "Билеты в кино", MerchantName: "Кинотеатр «Луч»", MCC: "7832", ByCard: true,
		},
		{
			ID: "tx-0023", AccountID: "acc-001",
			Amount: minor(1_290, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(10, 8, 30), ValueAt: at(10, 8, 30),
			Description: "Оплата мобильной связи", MerchantName: "Оператор «Связь+»", MCC: "4814", ByCard: false,
		},
		{
			ID: "tx-0024", AccountID: "acc-001",
			Amount: minor(399, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(12, 12, 0), ValueAt: at(12, 12, 0),
			Description: "Подписка на музыку", MerchantName: "Сервис «Мелодия»", MCC: "5815", ByCard: true,
		},
		{
			ID: "tx-0022", AccountID: "acc-001",
			Amount: minor(5_410, 60), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(15, 11, 20), ValueAt: at(15, 11, 20),
			Description: "Оплата ЖКХ", MerchantName: "УК «Квартал»", MCC: "4900", ByCard: false,
		},
		{
			ID: "tx-0026", AccountID: "acc-001",
			Amount: minor(20_000, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(20, 13, 0), ValueAt: at(20, 13, 0),
			Description: "Погашение кредитной карты", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0025", AccountID: "acc-001",
			Amount: minor(2_345, 50), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(22, 18, 50), ValueAt: at(22, 18, 50),
			Description: "Покупка продуктов", MerchantName: "Супермаркет «Колос»", MCC: "5411", ByCard: true,
		},
		{
			ID: "tx-0028", AccountID: "acc-001",
			Amount: minor(740, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(27, 22, 15), ValueAt: at(27, 22, 15),
			Description: "Поездка на такси", MerchantName: "Такси «Быстро»", MCC: "4121", ByCard: true,
		},
		{
			ID: "tx-0029", AccountID: "acc-001",
			Amount: minor(1_120, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(31, 9, 5), ValueAt: at(31, 9, 5),
			Description: "Оплата в кафе", MerchantName: "Кофейня «Зерно»", MCC: "5814", ByCard: true,
		},
		{
			ID: "tx-0030", AccountID: "acc-001",
			Amount: minor(2_199, 0), Direction: model.Debit, Status: model.TransactionPending,
			BookedAt: at(32, 20, 15), ValueAt: at(32, 20, 15),
			Description: "Покупка книг", MerchantName: "Книжный «Полка»", MCC: "5942", ByCard: true,
		},

		// --- acc-002: Mock Bank, кредитная карта (RUB) ---
		{
			ID: "tx-0007", AccountID: "acc-002",
			Amount: minor(4_200, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(9, 20, 30), ValueAt: at(9, 20, 30),
			Description: "Ужин в ресторане", MerchantName: "Ресторан «Печь»", MCC: "5812", ByCard: true,
		},
		{
			ID: "tx-0008", AccountID: "acc-002",
			Amount: minor(12_990, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(12, 14, 5), ValueAt: at(12, 14, 5),
			Description: "Покупка электроники", MerchantName: "Магазин «Техно»", MCC: "5732", ByCard: true,
		},

		{
			ID: "tx-0031", AccountID: "acc-002",
			Amount: minor(6_750, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-13, 16, 20), ValueAt: at(-13, 16, 20),
			Description: "Спортивные товары", MerchantName: "Магазин «Старт»", MCC: "5941", ByCard: true,
		},
		{
			ID: "tx-0020", AccountID: "acc-002",
			Amount: minor(15_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(-11, 13, 1), ValueAt: at(-11, 13, 1),
			Description: "Погашение задолженности", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0032", AccountID: "acc-002",
			Amount: minor(3_120, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-5, 21, 0), ValueAt: at(-5, 21, 0),
			Description: "Ужин в ресторане", MerchantName: "Ресторан «Печь»", MCC: "5812", ByCard: true,
		},
		{
			ID: "tx-0027", AccountID: "acc-002",
			Amount: minor(20_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(20, 13, 1), ValueAt: at(20, 13, 1),
			Description: "Погашение задолженности", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0033", AccountID: "acc-002",
			Amount: minor(8_400, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(25, 10, 30), ValueAt: at(25, 10, 30),
			Description: "Авиабилеты", MerchantName: "Авиакасса «Небо»", MCC: "4511", ByCard: true,
		},
		{
			ID: "tx-0034", AccountID: "acc-002",
			Amount: minor(1_560, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(29, 19, 0), ValueAt: at(29, 19, 0),
			Description: "Билеты в кино", MerchantName: "Кинотеатр «Луч»", MCC: "7832", ByCard: true,
		},

		// --- acc-003: Mock Bank, накопительный (USD) ---
		{
			ID: "tx-0010", AccountID: "acc-003",
			Amount: minor(2, 50), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(15, 0, 5), ValueAt: at(15, 0, 5),
			Description: "Начисление процентов", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0009", AccountID: "acc-003",
			Amount: minor(100, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(3, 11, 0), ValueAt: at(3, 11, 0),
			Description: "Пополнение счёта", MerchantName: "", MCC: "", ByCard: false,
		},

		{
			ID: "tx-0035", AccountID: "acc-003",
			Amount: minor(2, 40), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(-16, 0, 5), ValueAt: at(-16, 0, 5),
			Description: "Начисление процентов", MerchantName: "", MCC: "", ByCard: false,
		},

		// --- acc-004: Северный банк, зарплатный (RUB) ---
		{
			ID: "tx-0011", AccountID: "acc-004",
			Amount: minor(65_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(10, 9, 0), ValueAt: at(10, 9, 0),
			Description: "Зарплата за октябрь", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0013", AccountID: "acc-004",
			Amount: minor(5_870, 40), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(14, 12, 0), ValueAt: at(14, 12, 0),
			Description: "Оплата ЖКХ", MerchantName: "УК «Дом»", MCC: "4900", ByCard: false,
		},
		{
			ID: "tx-0012", AccountID: "acc-004",
			Amount: minor(2_134, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(11, 19, 45), ValueAt: at(11, 19, 45),
			Description: "Покупка продуктов", MerchantName: "Супермаркет «Колос»", MCC: "5411", ByCard: true,
		},
		{
			ID: "tx-0037", AccountID: "acc-004",
			Amount: minor(65_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(-21, 9, 0), ValueAt: at(-21, 9, 0),
			Description: "Зарплата за сентябрь", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0041", AccountID: "acc-004",
			Amount: minor(10_000, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-20, 10, 0), ValueAt: at(-20, 10, 0),
			Description: "Перевод на накопительный счёт", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0038", AccountID: "acc-004",
			Amount: minor(5_640, 20), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-17, 12, 0), ValueAt: at(-17, 12, 0),
			Description: "Оплата ЖКХ", MerchantName: "УК «Дом»", MCC: "4900", ByCard: false,
		},
		{
			ID: "tx-0039", AccountID: "acc-004",
			Amount: minor(3_200, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-15, 8, 45), ValueAt: at(-15, 8, 45),
			Description: "Заправка", MerchantName: "АЗС «Трасса»", MCC: "5541", ByCard: true,
		},
		{
			ID: "tx-0040", AccountID: "acc-004",
			Amount: minor(1_978, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(-12, 19, 30), ValueAt: at(-12, 19, 30),
			Description: "Покупка продуктов", MerchantName: "Супермаркет «Колос»", MCC: "5411", ByCard: true,
		},
		{
			ID: "tx-0044", AccountID: "acc-004",
			Amount: minor(10_000, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(11, 10, 0), ValueAt: at(11, 10, 0),
			Description: "Перевод на накопительный счёт", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0043", AccountID: "acc-004",
			Amount: minor(3_450, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(16, 8, 40), ValueAt: at(16, 8, 40),
			Description: "Заправка", MerchantName: "АЗС «Трасса»", MCC: "5541", ByCard: true,
		},
		{
			ID: "tx-0046", AccountID: "acc-004",
			Amount: minor(2_760, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(20, 18, 0), ValueAt: at(20, 18, 0),
			Description: "Абонемент в фитнес-клуб", MerchantName: "Фитнес-клуб «Сила»", MCC: "7997", ByCard: true,
		},
		{
			ID: "tx-0047", AccountID: "acc-004",
			Amount: minor(1_245, 90), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(24, 20, 10), ValueAt: at(24, 20, 10),
			Description: "Оплата в аптеке", MerchantName: "Аптека «Здоровье»", MCC: "5912", ByCard: true,
		},
		{
			ID: "tx-0048", AccountID: "acc-004",
			Amount: minor(2_389, 30), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(28, 19, 25), ValueAt: at(28, 19, 25),
			Description: "Покупка продуктов", MerchantName: "Супермаркет «Колос»", MCC: "5411", ByCard: true,
		},
		{
			ID: "tx-0049", AccountID: "acc-004",
			Amount: minor(3_100, 0), Direction: model.Debit, Status: model.TransactionPending,
			BookedAt: at(32, 8, 40), ValueAt: at(32, 8, 40),
			Description: "Заправка", MerchantName: "АЗС «Трасса»", MCC: "5541", ByCard: true,
		},

		// --- acc-005: Северный банк, закрытый вклад (RUB) ---
		{
			ID: "tx-0014", AccountID: "acc-005",
			Amount: minor(3_000, 0), Direction: model.Debit, Status: model.TransactionBooked,
			BookedAt: at(2, 10, 0), ValueAt: at(2, 10, 0),
			Description: "Закрытие вклада, перевод на счёт", MerchantName: "", MCC: "", ByCard: false,
		},

		// --- acc-006: Северный банк, накопительный (RUB) ---
		{
			ID: "tx-0042", AccountID: "acc-006",
			Amount: minor(10_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(-20, 10, 1), ValueAt: at(-20, 10, 1),
			Description: "Пополнение с зарплатного счёта", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0050", AccountID: "acc-006",
			Amount: minor(312, 50), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(0, 0, 5), ValueAt: at(0, 0, 5),
			Description: "Начисление процентов", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0045", AccountID: "acc-006",
			Amount: minor(10_000, 0), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(11, 10, 1), ValueAt: at(11, 10, 1),
			Description: "Пополнение с зарплатного счёта", MerchantName: "", MCC: "", ByCard: false,
		},
		{
			ID: "tx-0051", AccountID: "acc-006",
			Amount: minor(356, 80), Direction: model.Credit, Status: model.TransactionBooked,
			BookedAt: at(30, 0, 5), ValueAt: at(30, 0, 5),
			Description: "Начисление процентов", MerchantName: "", MCC: "", ByCard: false,
		},
	}

	for _, c := range clients {
		if err := s.AddClient(c); err != nil {
			return fmt.Errorf("генерация клиентов %s: %w", c.ID, err)
		}
	}
	for _, acc := range accounts {
		if err := s.AddAccount(acc); err != nil {
			return fmt.Errorf("генерация счетов %s: %w", acc.ID, err)
		}
	}
	for _, trx := range transactions {
		if err := s.AddTransaction(trx); err != nil {
			return fmt.Errorf("генерация платежей %s: %w", trx.ID, err)
		}
	}
	return nil
}
