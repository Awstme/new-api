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

import { PasswordInput } from '@/components/password-input'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

interface FeishuNotifyFieldsProps {
  webhookUrl: string
  webhookSecret: string
  onWebhookUrlChange: (value: string) => void
  onWebhookSecretChange: (value: string) => void
}

export function FeishuNotifyFields(props: FeishuNotifyFieldsProps) {
  const { t } = useTranslation()

  return (
    <>
      <div className='space-y-1.5'>
        <Label htmlFor='feishuWebhookUrl'>{t('Feishu Webhook URL')}</Label>
        <Input
          id='feishuWebhookUrl'
          type='url'
          className='h-9'
          value={props.webhookUrl}
          onChange={(e) => props.onWebhookUrlChange(e.target.value)}
          placeholder='https://open.feishu.cn/open-apis/bot/v2/hook/...'
        />
        <p className='text-muted-foreground text-xs'>
          {t('Supports Feishu and Lark custom bot webhook URLs')}
        </p>
      </div>

      <div className='space-y-1.5'>
        <Label htmlFor='feishuWebhookSecret'>
          {t('Feishu Signing Secret')}
        </Label>
        <PasswordInput
          id='feishuWebhookSecret'
          value={props.webhookSecret}
          onChange={(e) => props.onWebhookSecretChange(e.target.value)}
          placeholder={t('Optional signing secret for signature verification')}
        />
        <p className='text-muted-foreground text-xs'>
          {t(
            'Leave empty if signature verification is disabled on the Feishu bot'
          )}
        </p>
      </div>

      <div className='bg-muted/50 rounded-lg border p-3 sm:p-4'>
        <h5 className='mb-1.5 text-sm font-medium sm:mb-2'>
          {t('Setup Instructions')}
        </h5>
        <ol className='text-muted-foreground space-y-1 text-xs'>
          <li>{t('1. Add a custom bot in your Feishu or Lark group chat')}</li>
          <li>
            {t(
              '2. Copy the webhook URL and optionally enable signature verification'
            )}
          </li>
          <li>
            {t(
              '3. Paste the webhook URL and signing secret (if enabled) above'
            )}
          </li>
        </ol>
        <p className='text-muted-foreground mt-3 text-xs'>
          {t('Learn more:')}{' '}
          <a
            href='https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot'
            target='_blank'
            rel='noopener noreferrer'
            className='text-primary underline underline-offset-4'
          >
            {t('Feishu Bot Documentation')}
          </a>
        </p>
      </div>
    </>
  )
}
