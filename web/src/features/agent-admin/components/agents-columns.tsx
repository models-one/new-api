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
import type { ColumnDef } from '@tanstack/react-table'
import { ChevronRight } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { TimestampCell } from '@/components/activity-time-cell'
import { LongText } from '@/components/long-text'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { AGENT_ADMIN_STATUSES, AGENT_ADMIN_TYPES } from '../constants'
import type { AgentAdminRow } from '../types'
import { AgentsRowActions } from './agents-row-actions'

export function useAgentsColumns(
  onDrillDown?: (agent: AgentAdminRow) => void
): ColumnDef<AgentAdminRow>[] {
  const { t } = useTranslation()
  const currency = useSystemConfigStore((state) => state.config.currency)

  return useMemo<ColumnDef<AgentAdminRow>[]>(
    () => [
      {
        accessorKey: 'name',
        header: t('Agent'),
        cell: ({ row }) => (
          <div className='flex min-w-[160px] flex-col gap-1'>
            <LongText className='max-w-[180px] text-sm font-normal'>
              {row.original.name}
            </LongText>
            <span
              data-table-text='secondary'
              className='text-muted-foreground text-xs tabular-nums'
            >
              #{row.original.id}
              {row.original.parent_agent_id > 0
                ? ` ← #${row.original.parent_agent_id}`
                : ''}
            </span>
          </div>
        ),
        enableHiding: false,
        size: 200,
        meta: { mobileTitle: true },
      },
      {
        accessorKey: 'owner_username',
        header: t('Owner'),
        cell: ({ row }) => (
          <div className='flex min-w-[120px] flex-col gap-1'>
            <LongText className='max-w-[160px] text-sm font-normal'>
              {row.original.owner_username}
            </LongText>
            <span
              data-table-text='secondary'
              className='text-muted-foreground text-xs tabular-nums'
            >
              {t('User ID')}: {row.original.owner_user_id}
            </span>
          </div>
        ),
        size: 170,
        meta: { mobileOrder: 10 },
      },
      {
        accessorKey: 'primary_domain',
        header: t('Domain'),
        cell: ({ row }) => (
          <div className='flex min-w-[140px] flex-col gap-1'>
            <span className='text-sm'>
              {row.original.primary_domain || '-'}
            </span>
            <span
              data-table-text='secondary'
              className='text-muted-foreground text-xs tabular-nums'
            >
              {t('Sub-users')}: {row.original.sub_user_count ?? 0}
            </span>
          </div>
        ),
        enableSorting: false,
        size: 170,
      },
      {
        accessorKey: 'type',
        header: t('Type'),
        cell: ({ row }) => {
          const config = AGENT_ADMIN_TYPES[row.original.type]
          if (!config) return null
          return (
            <StatusBadge
              label={t(config.labelKey)}
              variant={config.variant}
              copyable={false}
              className='font-normal'
            />
          )
        },
        enableSorting: false,
        size: 110,
        meta: { mobileBadge: true },
      },
      {
        accessorKey: 'level',
        header: t('Tier'),
        cell: ({ row }) => {
          const childCount = row.original.child_agent_count ?? 0
          return (
            <div className='flex items-center gap-1.5'>
              <span className='text-sm tabular-nums'>
                L{row.original.level + 1}
              </span>
              {childCount > 0 && onDrillDown && (
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='h-6 px-2 text-xs'
                  onClick={() => onDrillDown(row.original)}
                >
                  {t('Downstream')} ({childCount})
                  <ChevronRight className='ml-0.5 h-3 w-3' />
                </Button>
              )}
            </div>
          )
        },
        enableSorting: false,
        size: 160,
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        cell: ({ row }) => {
          const config =
            AGENT_ADMIN_STATUSES[
              row.original.status as keyof typeof AGENT_ADMIN_STATUSES
            ]
          if (!config) return null
          return (
            <StatusBadge
              label={t(config.labelKey)}
              variant={config.variant}
              copyable={false}
              className='font-normal'
            />
          )
        },
        filterFn: (row, id, value) => value.includes(String(row.getValue(id))),
        enableSorting: false,
        size: 110,
        meta: { mobileBadge: true },
      },
      {
        id: 'earnings',
        accessorKey: 'earning_quota',
        header: t('Withdrawable earnings'),
        cell: ({ row }) => (
          <div className='flex min-w-[140px] flex-col gap-1'>
            <span className='text-sm tabular-nums'>
              {formatQuotaWithCurrency(row.original.earning_quota)}
            </span>
            <span
              data-table-text='secondary'
              className='text-muted-foreground text-xs tabular-nums'
            >
              {t('Total earned')}:{' '}
              {formatQuotaWithCurrency(row.original.history_earning_quota)}
            </span>
          </div>
        ),
        enableSorting: false,
        size: 190,
        meta: { mobileOrder: 20 },
      },
      {
        accessorKey: 'rebate_rate_percent',
        header: t('Rebate rate'),
        cell: ({ row }) => (
          <span className='text-sm tabular-nums'>
            {row.original.type === 'affiliate'
              ? `${row.original.rebate_rate_percent}%`
              : '-'}
          </span>
        ),
        enableSorting: false,
        size: 110,
      },
      {
        accessorKey: 'created_at',
        header: t('Created At'),
        cell: ({ row }) => (
          <TimestampCell
            timestamp={row.original.created_at}
            format='absolute'
            justNowLabel={t('Just now')}
          />
        ),
        size: 180,
        meta: { mobileHidden: true },
      },
      {
        id: 'actions',
        header: () => t('Actions'),
        cell: ({ row }) => <AgentsRowActions row={row} />,
        meta: { pinned: 'right' as const },
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [t, currency]
  )
}
