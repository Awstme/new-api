/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { describe, expect, test } from 'vitest'

import { PAYMENT_TYPES } from '../../constants'
import { isSafeAlipayRedirectUrl } from '../../hooks/use-alipay-payment'
import { requestPaymentAmount } from '../../hooks/use-payment'
import type { TopupInfo } from '../../types'
import {
  dispatchSelectedPayment,
  getPaymentMinimum,
  isAlipayOfficialPayment,
} from '../payment'

describe('Alipay official payment routing', () => {
  test('distinguishes alipay_official from epay alipay', () => {
    expect(isAlipayOfficialPayment(PAYMENT_TYPES.ALIPAY_OFFICIAL)).toBe(true)
    expect(isAlipayOfficialPayment(PAYMENT_TYPES.ALIPAY)).toBe(false)
  })

  test('dispatches alipay_official to its dedicated processor', async () => {
    const calls: string[] = []
    const ok = await dispatchSelectedPayment(
      { name: 'Alipay', type: PAYMENT_TYPES.ALIPAY_OFFICIAL },
      50,
      null,
      {
        regular: async () => {
          calls.push('regular')
          return false
        },
        waffo: async () => {
          calls.push('waffo')
          return false
        },
        waffoPancake: async () => {
          calls.push('pancake')
          return false
        },
        alipayOfficial: async (amount) => {
          calls.push(`alipay:${amount}`)
          return true
        },
      }
    )

    expect(ok).toBe(true)
    expect(calls).toEqual(['alipay:50'])
  })

  test('routes amount quotes to the alipayOfficial calculator', async () => {
    const amount = await requestPaymentAmount(
      100,
      PAYMENT_TYPES.ALIPAY_OFFICIAL,
      {
        regular: async () => ({ success: true, data: '1' }),
        stripe: async () => ({ success: true, data: '2' }),
        waffo: async () => ({ success: true, data: '3' }),
        waffoPancake: async () => ({ success: true, data: '4' }),
        alipayOfficial: async (req) => ({
          success: true,
          data: String(req.amount * 0.9),
        }),
      }
    )

    expect(amount).toBe(90)
  })

  test('applies alipay_official_min_topup when resolving payment minimum', () => {
    const info: TopupInfo = {
      enable_online_topup: false,
      enable_stripe_topup: false,
      enable_alipay_official_topup: true,
      alipay_official_min_topup: 10,
      pay_methods: [],
      min_topup: 1,
      stripe_min_topup: 5,
      amount_options: [],
      discount: {},
    }

    expect(
      getPaymentMinimum(info, { type: PAYMENT_TYPES.ALIPAY_OFFICIAL })
    ).toBe(10)
    expect(
      getPaymentMinimum(info, {
        type: PAYMENT_TYPES.ALIPAY_OFFICIAL,
        min_topup: 20,
      })
    ).toBe(20)
  })

  test('validates Alipay redirect URL schemes strictly', () => {
    expect(
      isSafeAlipayRedirectUrl('https://openapi.alipay.com/gateway.do?a=1')
    ).toBe(true)
    expect(isSafeAlipayRedirectUrl('http://localhost:8080/pay')).toBe(true)
    expect(isSafeAlipayRedirectUrl('javascript:alert(1)')).toBe(false)
    expect(isSafeAlipayRedirectUrl('data:text/html,hi')).toBe(false)
    expect(isSafeAlipayRedirectUrl('/relative/path')).toBe(false)
    expect(isSafeAlipayRedirectUrl('')).toBe(false)
  })
})
