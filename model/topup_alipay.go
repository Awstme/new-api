package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentMethodAlipayOfficial   = "alipay_official"
	PaymentProviderAlipayOfficial = "alipay_official"
)

var ErrAlipayAmountMismatch = errors.New("alipay payment amount mismatch")

// RechargeAlipay atomically settles an official Alipay top-up order inside a single
// transaction with row-level locking, provider guard, exact amount check, and idempotency.
func RechargeAlipay(tradeNo string, alipayTradeNo string, paidAmount decimal.Decimal, callerIp string) (alreadyDone bool, err error) {
	if tradeNo == "" {
		return false, errors.New("payment order number not provided")
	}

	refCol := "`trade_no`"
	if common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		refCol = `"trade_no"`
	}

	var quotaToAdd int
	topUp := &TopUp{}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where(refCol+" = ?", tradeNo).First(topUp).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTopUpNotFound
			}
			return err
		}
		if topUp.PaymentProvider != PaymentProviderAlipayOfficial {
			return ErrPaymentMethodMismatch
		}
		if topUp.Status == common.TopUpStatusSuccess {
			alreadyDone = true
			return nil
		}
		if topUp.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}

		expectedAmount := decimal.NewFromFloat(topUp.Money).Round(2)
		if !paidAmount.Round(2).Equal(expectedAmount) {
			return ErrAlipayAmountMismatch
		}

		var quotaErr error
		quotaToAdd, quotaErr = topUp.creditedQuota()
		if quotaErr != nil {
			return quotaErr
		}

		topUp.CompleteTime = common.GetTimestamp()
		topUp.Status = common.TopUpStatusSuccess
		if err := tx.Save(topUp).Error; err != nil {
			return err
		}
		return creditTopUpQuota(tx, topUp.UserId, quotaToAdd, nil)
	})
	if err != nil {
		if !errors.Is(err, ErrTopUpNotFound) &&
			!errors.Is(err, ErrPaymentMethodMismatch) &&
			!errors.Is(err, ErrTopUpStatusInvalid) &&
			!errors.Is(err, ErrAlipayAmountMismatch) {
			common.SysError(common.LogText("alipay topup failed: %s", err.Error()))
		}
		return false, err
	}
	if alreadyDone {
		return true, nil
	}

	syncCreditUserQuotaCache(topUp.UserId, quotaToAdd, common.LogText("alipay topup"))
	common.SysLog(common.LogText("Alipay top-up succeeded trade_no=%s alipay_trade_no=%s user_id=%d quota_to_add=%d money=%.2f", topUp.TradeNo, alipayTradeNo, topUp.UserId, quotaToAdd, topUp.Money))
	var logMsg *common.Message
	if alipayTradeNo != "" {
		logMsg = common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}, platform trade no: {{trade_no}}", map[string]any{
			"provider": "Alipay",
			"quota":    logger.FormatQuota(quotaToAdd),
			"amount":   fmt.Sprintf("%.2f", topUp.Money),
			"trade_no": alipayTradeNo,
		})
	} else {
		logMsg = common.NewMessage("{{provider}} top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}", map[string]any{
			"provider": "Alipay",
			"quota":    logger.FormatQuota(quotaToAdd),
			"amount":   fmt.Sprintf("%.2f", topUp.Money),
		})
	}
	RecordTopupLog(
		topUp.UserId,
		logMsg,
		callerIp,
		topUp.PaymentMethod,
		PaymentProviderAlipayOfficial,
	)
	return false, nil
}
