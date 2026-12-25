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
import i18next from 'i18next'
import { useState, useCallback } from 'react'
import { toast } from 'sonner'

import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'

import { isApiSuccess } from '../api'
import { getPaymentErrorTranslation } from '../lib/payment'
import type { AmountRequest, AmountResponse, ApiResponse } from '../types'

export type AlipayPaymentResponse = ApiResponse<
  { pay_url?: string; order_id?: string } | string
>

export async function calculateAlipayAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/alipay/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

export async function requestAlipayPayment(
  request: AmountRequest
): Promise<AlipayPaymentResponse> {
  const res = await api.post('/api/user/alipay/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

function getPayUrl(data: unknown): string | null {
  if (!data || typeof data !== 'object') {
    return null
  }
  if ('pay_url' in data && typeof data.pay_url === 'string') {
    return data.pay_url
  }
  return null
}

export function isSafeAlipayRedirectUrl(value: string): boolean {
  const trimmed = value.trim()
  if (!trimmed) {
    return false
  }
  try {
    const parsed = new URL(trimmed)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

function getFallbackErrorMessage(
  message: string | undefined,
  data: unknown
): string {
  if (typeof data === 'string' && data.trim()) {
    return data
  }
  return (
    (message && message !== 'success' ? message : undefined) ||
    i18next.t('Payment request failed')
  )
}

/**
 * Hook for official Alipay hosted checkout (auto-switches PC page.pay / mobile wap.pay).
 */
export function useAlipayPayment() {
  const [processing, setProcessing] = useState(false)

  const processAlipayPayment = useCallback(async (topupAmount: number) => {
    setProcessing(true)
    try {
      const response = await requestAlipayPayment({ amount: topupAmount })
      if (isApiSuccess(response)) {
        const payUrl = getPayUrl(response.data)
        if (payUrl) {
          if (!isSafeAlipayRedirectUrl(payUrl)) {
            toast.error(i18next.t('Invalid payment redirect URL'))
            return false
          }
          toast.success(i18next.t('Redirecting to payment page...'))
          window.location.href = payUrl
          return true
        }
      }

      handleServerError(response, undefined, {
        title:
          getPaymentErrorTranslation(response) ??
          getFallbackErrorMessage(response.message, response.data),
      })
      return false
    } catch (error) {
      handleServerError(error, i18next.t('Payment request failed'))
      return false
    } finally {
      setProcessing(false)
    }
  }, [])

  return { processing, processAlipayPayment }
}
