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
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

import { SettingsSwitchField } from '../components/settings-form-layout'
import type { AlipaySettingsValues } from './alipay-settings'

interface AlipaySettingsSectionProps {
  values: AlipaySettingsValues
  onValueChange: <K extends keyof AlipaySettingsValues>(
    key: K,
    value: AlipaySettingsValues[K]
  ) => void
}

export function AlipaySettingsSection(props: AlipaySettingsSectionProps) {
  const { t } = useTranslation()

  const handleMinTopUpChange = (raw: string) => {
    if (raw === '') {
      props.onValueChange('minTopUp', 0)
      return
    }
    const parsed = Number.parseFloat(raw)
    if (Number.isFinite(parsed) && parsed >= 0) {
      props.onValueChange('minTopUp', parsed)
    }
  }

  return (
    <div className='space-y-4'>
      <div>
        <h3 className='text-lg font-medium'>{t('Alipay Official Gateway')}</h3>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Official Alipay OpenAPI integration (RSA2 public-key mode, auto-switches PC and mobile web checkout)'
          )}
        </p>
      </div>

      <div className='rounded-md bg-blue-50 p-4 text-sm text-blue-900 dark:bg-blue-950 dark:text-blue-100'>
        <p className='mb-2 font-medium'>{t('Callback Configuration:')}</p>
        <ul className='list-inside list-disc space-y-1'>
          <li>
            {t('Async Notify URL:')}{' '}
            <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
              {'<CallbackAddress>/api/alipay/notify'}
            </code>
          </li>
          <li>
            {t('Sync Return URL:')}{' '}
            <code className='rounded bg-blue-100 px-1 py-0.5 text-xs dark:bg-blue-900'>
              {'<ServerAddress>/api/alipay/return'}
            </code>
          </li>
          <li>
            {t(
              'Uses RSA2 (SHA256withRSA) public-key mode and supports both wallet top-up and subscription plans.'
            )}
          </li>
        </ul>
      </div>

      <div className='grid gap-4 sm:grid-cols-2'>
        <SettingsSwitchField
          controlId='alipay-enabled'
          checked={props.values.enabled}
          onCheckedChange={(checked) => props.onValueChange('enabled', checked)}
          label={t('Enable Alipay Official')}
          className='py-0'
        />
        <SettingsSwitchField
          controlId='alipay-sandbox'
          checked={props.values.sandbox}
          onCheckedChange={(checked) => props.onValueChange('sandbox', checked)}
          label={t('Sandbox mode')}
          className='py-0'
        />
      </div>

      <div className='grid gap-6 md:grid-cols-3'>
        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-app-id'>{t('Alipay AppID')}</Label>
          <Input
            id='alipay-app-id'
            placeholder='2021000123456789'
            autoComplete='off'
            value={props.values.appId}
            onChange={(event) =>
              props.onValueChange('appId', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t('Application ID from Alipay Open Platform')}
          </p>
        </div>

        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-display-name'>{t('Display Name')}</Label>
          <Input
            id='alipay-display-name'
            placeholder={t('Alipay')}
            value={props.values.displayName}
            onChange={(event) =>
              props.onValueChange('displayName', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t('Payment method label shown to users')}
          </p>
        </div>

        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-min-topup'>
            {t('Minimum top-up (site currency)')}
          </Label>
          <Input
            id='alipay-min-topup'
            type='number'
            step='0.01'
            min={0}
            value={props.values.minTopUp}
            onChange={(event) => handleMinTopUpChange(event.target.value)}
          />
          <p className='text-muted-foreground text-xs'>
            {t('Set to 0 to inherit the General minimum top-up')}
          </p>
        </div>
      </div>

      <div className='grid gap-6 md:grid-cols-2 md:items-start'>
        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-private-key'>
            {t('Application private key (RSA2)')}
          </Label>
          <Textarea
            id='alipay-private-key'
            rows={4}
            placeholder='MIIEvQIBADANBgkqhkiG9w0BAQEFAASC...'
            autoComplete='off'
            spellCheck={false}
            className='font-mono text-xs break-all'
            value={props.values.privateKey}
            onChange={(event) =>
              props.onValueChange('privateKey', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t(
              'Leave blank to keep the existing key. Supports raw Base64 or PEM (PKCS#1 / PKCS#8).'
            )}
          </p>
        </div>

        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-public-key'>{t('Alipay public key')}</Label>
          <Textarea
            id='alipay-public-key'
            rows={4}
            placeholder='MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A...'
            autoComplete='off'
            spellCheck={false}
            className='font-mono text-xs break-all'
            value={props.values.alipayPublicKey}
            onChange={(event) =>
              props.onValueChange('alipayPublicKey', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t(
              'Use the Alipay public key (not the application public key) to verify callbacks.'
            )}
          </p>
        </div>
      </div>

      <div className='grid gap-6 md:grid-cols-2'>
        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-notify-url'>
            {t('Custom Async Notify URL (optional)')}
          </Label>
          <Input
            id='alipay-notify-url'
            placeholder='https://api.example.com/api/alipay/notify'
            value={props.values.notifyUrl}
            onChange={(event) =>
              props.onValueChange('notifyUrl', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t('Leave blank to use <CallbackAddress>/api/alipay/notify')}
          </p>
        </div>

        <div className='grid gap-1.5'>
          <Label htmlFor='alipay-return-url'>
            {t('Custom Sync Return URL (optional)')}
          </Label>
          <Input
            id='alipay-return-url'
            placeholder='https://api.example.com/api/alipay/return'
            value={props.values.returnUrl}
            onChange={(event) =>
              props.onValueChange('returnUrl', event.target.value)
            }
          />
          <p className='text-muted-foreground text-xs'>
            {t('Leave blank to use <ServerAddress>/api/alipay/return')}
          </p>
        </div>
      </div>
    </div>
  )
}
