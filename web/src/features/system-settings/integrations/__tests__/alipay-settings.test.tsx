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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState, type ComponentProps } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import {
  ALIPAY_SETTINGS_DEFAULTS,
  type AlipaySettingsValues,
} from '../alipay-settings'
import { PaymentSettingsSection } from '../payment-settings-section'

type PaymentProps = ComponentProps<typeof PaymentSettingsSection>

const baseDefaults: PaymentProps['defaultValues'] = {
  PayAddress: '',
  EpayId: '',
  EpayKey: '',
  EpaySignType: 'MD5',
  EpayMerchantPrivateKey: '',
  EpayPlatformPublicKey: '',
  Price: 7,
  MinTopUp: 1,
  CustomCallbackAddress: '',
  PayMethods: '[]',
  AmountOptions: '[]',
  AmountDiscount: '{}',
  StripeApiSecret: '',
  StripeWebhookSecret: '',
  StripePriceId: '',
  StripeUnitPrice: 8,
  StripeMinTopUp: 1,
  StripePromotionCodesEnabled: false,
  CreemApiKey: '',
  CreemWebhookSecret: '',
  CreemTestMode: false,
  CreemProducts: '[]',
}

function Fixture(props: { alipayDefaults?: Partial<AlipaySettingsValues> }) {
  const [actions, setActions] = useState<HTMLDivElement | null>(null)
  return (
    <SettingsPageProvider actionsContainer={actions}>
      <div ref={setActions} />
      <PaymentSettingsSection
        defaultValues={baseDefaults}
        waffoDefaultValues={{
          WaffoEnabled: false,
          WaffoApiKey: '',
          WaffoPrivateKey: '',
          WaffoPublicCert: '',
          WaffoSandboxPublicCert: '',
          WaffoSandboxApiKey: '',
          WaffoSandboxPrivateKey: '',
          WaffoSandbox: false,
          WaffoMerchantId: '',
          WaffoCurrency: 'USD',
          WaffoUnitPrice: 1,
          WaffoMinTopUp: 1,
          WaffoNotifyUrl: '',
          WaffoReturnUrl: '',
          WaffoPayMethods: '[]',
        }}
        waffoPancakeDefaultValues={{
          WaffoPancakeMerchantID: '',
          WaffoPancakePrivateKey: '',
          WaffoPancakeReturnURL: '',
        }}
        alipayDefaultValues={{
          ...ALIPAY_SETTINGS_DEFAULTS,
          ...props.alipayDefaults,
        }}
        complianceDefaults={{
          confirmed: true,
          termsVersion: 'v1',
          confirmedAt: 1,
          confirmedBy: 1,
        }}
      />
    </SettingsPageProvider>
  )
}

async function openAlipayTab(alipayDefaults?: Partial<AlipaySettingsValues>) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Fixture alipayDefaults={alipayDefaults} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('tab', { name: 'Alipay' }))
  return user
}

afterEach(() => vi.restoreAllMocks())

describe('Alipay official gateway settings', () => {
  it('saves RSA2 keys and AppID before enabling the gateway', async () => {
    const request = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const user = await openAlipayTab()

    await user.type(screen.getByLabelText('Alipay AppID'), ' 2021000123456789 ')
    await user.type(
      screen.getByLabelText('Application private key (RSA2)'),
      ' app-private-key '
    )
    await user.type(
      screen.getByLabelText('Alipay public key'),
      ' alipay-public-key '
    )
    await user.click(screen.getByRole('switch', { name: 'Enable Alipay Official' }))
    await user.click(screen.getByRole('button', { name: 'Save all settings' }))

    await waitFor(() => expect(request).toHaveBeenCalledTimes(4))
    expect(request.mock.calls.map((call) => call[1])).toEqual([
      { key: 'alipay_setting.private_key', value: 'app-private-key' },
      { key: 'alipay_setting.alipay_public_key', value: 'alipay-public-key' },
      { key: 'alipay_setting.app_id', value: '2021000123456789' },
      { key: 'alipay_setting.enabled', value: true },
    ])
  })

  it('keeps the existing private key when saving other fields with private key blank', async () => {
    const request = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    const user = await openAlipayTab({
      enabled: true,
      appId: '2021000123456789',
      alipayPublicKey: 'saved-pub-key',
      sandbox: false,
    })

    expect(screen.getByLabelText('Application private key (RSA2)')).toHaveValue(
      ''
    )
    await user.click(screen.getByRole('switch', { name: 'Sandbox mode' }))
    await user.click(screen.getByRole('button', { name: 'Save all settings' }))

    await waitFor(() =>
      expect(request).toHaveBeenCalledWith('/api/option/', {
        key: 'alipay_setting.sandbox',
        value: true,
      })
    )
    expect(request).toHaveBeenCalledTimes(1)
  })
})
