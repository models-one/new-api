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
import { useQuery } from '@tanstack/react-query'
import type {
  ColumnFiltersState,
  OnChangeFn,
  PaginationState,
} from '@tanstack/react-table'
import { ChevronRight } from 'lucide-react'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { Button } from '@/components/ui/button'

import { listAgents } from '../api'
import { getAgentStatusOptions, getAgentTypeOptions } from '../constants'
import type { AgentAdminRow } from '../types'
import { useAgentsColumns } from './agents-columns'

function readFirstFilterValue(
  columnFilters: ColumnFiltersState,
  columnId: string
): string {
  const value = columnFilters.find((filter) => filter.id === columnId)?.value
  if (Array.isArray(value)) return String(value[0] ?? '')
  return value === undefined ? '' : String(value)
}

interface CrumbItem {
  id: number
  name: string
  level: number
}

export function AgentsTable() {
  const { t } = useTranslation()
  const [scope, setScope] = useState<'direct' | 'all'>('direct')
  const [crumbs, setCrumbs] = useState<CrumbItem[]>([])
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [globalFilter, setGlobalFilter] = useState('')
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])

  const handleDrillDown = useCallback((agent: AgentAdminRow) => {
    setScope('direct')
    setCrumbs((prev) => {
      if (prev.some((c) => c.id === agent.id)) return prev
      return [...prev, { id: agent.id, name: agent.name, level: agent.level }]
    })
    setPagination((current) => ({ ...current, pageIndex: 0 }))
  }, [])

  const columns = useAgentsColumns(handleDrillDown)

  const handleGlobalFilterChange: OnChangeFn<string> = (updater) => {
    setGlobalFilter(updater)
    setPagination((current) => ({ ...current, pageIndex: 0 }))
  }

  const handleColumnFiltersChange: OnChangeFn<ColumnFiltersState> = (
    updater
  ) => {
    setColumnFilters(updater)
    setPagination((current) => ({ ...current, pageIndex: 0 }))
  }

  const keyword = globalFilter.trim()
  const status = readFirstFilterValue(columnFilters, 'status')
  const type = readFirstFilterValue(columnFilters, 'type')
  const activeParentId = crumbs.at(-1)?.id

  const agentsQuery = useQuery({
    queryKey: [
      'agent-admin',
      'agents',
      pagination.pageIndex + 1,
      pagination.pageSize,
      keyword,
      status,
      type,
      scope,
      activeParentId ?? 0,
    ],
    queryFn: () =>
      listAgents({
        page: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        keyword,
        status,
        type,
        scope,
        parent_agent_id: activeParentId,
      }),
    placeholderData: (previousData) => previousData,
  })

  const { table } = useDataTable({
    data: agentsQuery.data?.items ?? [],
    columns,
    manualPagination: true,
    manualFiltering: true,
    pagination,
    onPaginationChange: setPagination,
    globalFilter,
    onGlobalFilterChange: handleGlobalFilterChange,
    columnFilters,
    onColumnFiltersChange: handleColumnFiltersChange,
    totalCount: agentsQuery.data?.total ?? 0,
  })

  return (
    <div className='flex flex-col gap-3'>
      <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm'>
        <div className='flex flex-wrap items-center gap-1'>
          <Button
            type='button'
            size='sm'
            variant={
              scope === 'direct' && crumbs.length === 0 ? 'default' : 'ghost'
            }
            className='h-7 px-2.5 text-xs'
            onClick={() => {
              setScope('direct')
              setCrumbs([])
              setPagination((c) => ({ ...c, pageIndex: 0 }))
            }}
          >
            {t('Platform Direct (L1)')}
          </Button>
          {crumbs.map((crumb, index) => (
            <span key={crumb.id} className='flex items-center gap-1'>
              <ChevronRight className='text-muted-foreground h-3.5 w-3.5' />
              <Button
                type='button'
                size='sm'
                variant={index === crumbs.length - 1 ? 'secondary' : 'ghost'}
                className='h-7 px-2 text-xs'
                onClick={() => {
                  setCrumbs((prev) => prev.slice(0, index + 1))
                  setPagination((c) => ({ ...c, pageIndex: 0 }))
                }}
              >
                {crumb.name} (L{crumb.level + 1})
              </Button>
            </span>
          ))}
        </div>
        <Button
          type='button'
          size='sm'
          variant={scope === 'all' ? 'default' : 'outline'}
          className='h-7 px-2.5 text-xs'
          onClick={() => {
            setScope(scope === 'all' ? 'direct' : 'all')
            setCrumbs([])
            setPagination((c) => ({ ...c, pageIndex: 0 }))
          }}
        >
          {t('All Tiers (Super Admin)')}
        </Button>
      </div>

      <DataTablePage
      table={table}
      columns={columns}
      isLoading={agentsQuery.isLoading}
      isFetching={agentsQuery.isFetching}
      fixedHeight={false}
      applyHeaderSize
      emptyTitle={t('No agents found')}
      emptyDescription={t(
        'No agents available. Try adjusting your search or filters.'
      )}
      skeletonKeyPrefix='agents-skeleton'
      toolbarProps={{
        searchPlaceholder: t('Filter by agent name or owner...'),
        searchDebounceMs: 500,
        filters: [
          {
            columnId: 'status',
            title: t('Status'),
            options: getAgentStatusOptions(t),
            singleSelect: true,
          },
          {
            columnId: 'type',
            title: t('Type'),
            options: getAgentTypeOptions(t),
            singleSelect: true,
          },
        ],
      }}
    />
    </div>
  )
}
