package domain

func CanUpdateTransactionStatus(from, to TransactionStatusID) bool {
	return from.Valid() && to.Valid() && (from == to ||
		(from == TransactionPending && (to == TransactionBooked || to == TransactionRejected)))
}
