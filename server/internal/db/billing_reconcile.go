package db

import (
	"context"
	"time"
)

// PendingCryptoPayment is an InventPay checkout we have not seen paid yet.
type PendingCryptoPayment struct {
	PaymentID string
	Kind      string // "subscription" | "credits"
	UserID    string
	Amount    float64
	CreatedAt time.Time
}

// ListPendingCryptoPayments returns InventPay checkouts still pending that are
// old enough for the webhook to have arrived (minAge) but recent enough to be
// worth asking about (maxAge). Subscriptions are crypto when currency=USDT;
// credit packs share one table with Polar, whose ids are UUIDs, so those are
// excluded by shape.
func (d *DB) ListPendingCryptoPayments(ctx context.Context, minAge, maxAge time.Duration) ([]PendingCryptoPayment, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT payment_id, 'subscription', user_id::text, amount, created_at
		  FROM subscriptions
		 WHERE status = 'pending' AND currency = 'USDT' AND COALESCE(payment_id, '') <> ''
		   AND created_at < now() - make_interval(secs => $1)
		   AND created_at > now() - make_interval(secs => $2)
		UNION ALL
		SELECT payment_id, 'credits', user_id::text, COALESCE(usd, 0)::float8, created_at
		  FROM ai_credit_purchases
		 WHERE status = 'pending'
		   AND payment_id !~* '^[0-9a-f]{8}-[0-9a-f]{4}-'
		   AND created_at < now() - make_interval(secs => $1)
		   AND created_at > now() - make_interval(secs => $2)
		 ORDER BY 5 DESC
		 LIMIT 200`, minAge.Seconds(), maxAge.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingCryptoPayment
	for rows.Next() {
		var p PendingCryptoPayment
		if err := rows.Scan(&p.PaymentID, &p.Kind, &p.UserID, &p.Amount, &p.CreatedAt); err != nil {
			return out, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
