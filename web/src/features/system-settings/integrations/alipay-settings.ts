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

export type AlipayBillingSettingsFields = {
  'alipay_setting.enabled': boolean
  'alipay_setting.app_id': string
  'alipay_setting.private_key': string
  'alipay_setting.alipay_public_key': string
  'alipay_setting.sandbox': boolean
  'alipay_setting.min_top_up': number
  'alipay_setting.notify_url': string
  'alipay_setting.return_url': string
  'alipay_setting.display_name': string
}

export const ALIPAY_BILLING_SETTINGS_DEFAULTS: AlipayBillingSettingsFields = {
  'alipay_setting.enabled': false,
  'alipay_setting.app_id': '',
  'alipay_setting.private_key': '',
  'alipay_setting.alipay_public_key': '',
  'alipay_setting.sandbox': false,
  'alipay_setting.min_top_up': 0,
  'alipay_setting.notify_url': '',
  'alipay_setting.return_url': '',
  'alipay_setting.display_name': 'Alipay',
}

export interface AlipaySettingsValues {
  enabled: boolean
  appId: string
  privateKey: string
  alipayPublicKey: string
  sandbox: boolean
  minTopUp: number
  notifyUrl: string
  returnUrl: string
  displayName: string
}

export const ALIPAY_SETTINGS_DEFAULTS: AlipaySettingsValues = {
  enabled: false,
  appId: '',
  privateKey: '',
  alipayPublicKey: '',
  sandbox: false,
  minTopUp: 0,
  notifyUrl: '',
  returnUrl: '',
  displayName: 'Alipay',
}

export function extractAlipaySettings(
  settings: Partial<AlipayBillingSettingsFields>
): AlipaySettingsValues {
  return {
    enabled: Boolean(settings['alipay_setting.enabled'] ?? false),
    appId: String(settings['alipay_setting.app_id'] ?? ''),
    privateKey: String(settings['alipay_setting.private_key'] ?? ''),
    alipayPublicKey: String(settings['alipay_setting.alipay_public_key'] ?? ''),
    sandbox: Boolean(settings['alipay_setting.sandbox'] ?? false),
    minTopUp: Number(settings['alipay_setting.min_top_up'] ?? 0) || 0,
    notifyUrl: String(settings['alipay_setting.notify_url'] ?? ''),
    returnUrl: String(settings['alipay_setting.return_url'] ?? ''),
    displayName: String(settings['alipay_setting.display_name'] ?? 'Alipay'),
  }
}

export function diffAlipaySettingsUpdates(
  current: AlipaySettingsValues,
  initial: AlipaySettingsValues
): Array<{ key: string; value: string | number | boolean }> {
  const updates: Array<{ key: string; value: string | number | boolean }> = []

  const trimmedPrivateKey = current.privateKey.trim()
  const trimmedPublicKey = current.alipayPublicKey.trim()
  const trimmedAppId = current.appId.trim()
  const trimmedNotifyUrl = current.notifyUrl.trim()
  const trimmedReturnUrl = current.returnUrl.trim()
  const trimmedDisplayName = current.displayName.trim()
  const safeMinTopUp =
    Number.isFinite(current.minTopUp) && current.minTopUp >= 0
      ? current.minTopUp
      : 0

  // Write credentials before toggling enabled so validation sees fresh keys.
  if (trimmedPrivateKey && trimmedPrivateKey !== initial.privateKey.trim()) {
    updates.push({
      key: 'alipay_setting.private_key',
      value: trimmedPrivateKey,
    })
  }
  if (trimmedPublicKey !== initial.alipayPublicKey.trim()) {
    updates.push({
      key: 'alipay_setting.alipay_public_key',
      value: trimmedPublicKey,
    })
  }
  if (trimmedAppId !== initial.appId.trim()) {
    updates.push({ key: 'alipay_setting.app_id', value: trimmedAppId })
  }
  if (current.sandbox !== initial.sandbox) {
    updates.push({ key: 'alipay_setting.sandbox', value: current.sandbox })
  }
  if (safeMinTopUp !== initial.minTopUp) {
    updates.push({ key: 'alipay_setting.min_top_up', value: safeMinTopUp })
  }
  if (trimmedNotifyUrl !== initial.notifyUrl.trim()) {
    updates.push({ key: 'alipay_setting.notify_url', value: trimmedNotifyUrl })
  }
  if (trimmedReturnUrl !== initial.returnUrl.trim()) {
    updates.push({ key: 'alipay_setting.return_url', value: trimmedReturnUrl })
  }
  if (trimmedDisplayName !== initial.displayName.trim()) {
    updates.push({
      key: 'alipay_setting.display_name',
      value: trimmedDisplayName,
    })
  }
  if (current.enabled !== initial.enabled) {
    updates.push({ key: 'alipay_setting.enabled', value: current.enabled })
  }

  return updates
}
