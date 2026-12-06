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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { handleServerError } from '@/lib/handle-server-error'

import {
  getAgentPricing,
  setAgentCostRate,
  setPlatformAgentRebate,
} from '../api'
import type { AgentAdminRow } from '../types'
import { useAgentAdmin } from './agent-admin-provider'

function formatRateNum(value: number): string {
  return String(Number(value.toFixed(6)))
}

export function AgentPricingDialog() {
  const { open, setOpen, currentAgent } = useAgentAdmin()

  if (open !== 'pricing' || !currentAgent) {
    return null
  }

  return (
    <AgentPricingDialogContent
      agent={currentAgent}
      onClose={() => setOpen(null)}
    />
  )
}

function AgentPricingDialogContent(props: {
  agent: AgentAdminRow
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const isPlatformTop = props.agent.parent_agent_id === 0
  const isAffiliate = props.agent.type === 'affiliate'
  const [group, setGroup] = useState('')
  const [rate, setRate] = useState('')
  const [rebateRate, setRebateRate] = useState(
    String(props.agent.rebate_rate_percent ?? 0)
  )

  const pricingQuery = useQuery({
    queryKey: ['agent-admin', 'pricing', props.agent.id],
    queryFn: () => getAgentPricing(props.agent.id),
    enabled: !isAffiliate,
  })

  const groups = pricingQuery.data?.groups ?? []
  const activeGroup = group || groups[0] || ''
  const activeRow = pricingQuery.data?.rows.find(
    (row) => row.group === activeGroup
  )
  const platformRatio =
    activeRow?.platform_group_ratio ??
    pricingQuery.data?.group_ratios?.[activeGroup] ??
    1
  const draftRateNum = Number(rate)

  const saveCostMutation = useMutation({
    mutationFn: () =>
      setAgentCostRate({
        agent_id: props.agent.id,
        group: activeGroup,
        rate: Number(rate),
      }),
    onSuccess: () => {
      toast.success(t('Wholesale rate saved'))
      setRate('')
      void queryClient.invalidateQueries({
        queryKey: ['agent-admin', 'pricing', props.agent.id],
      })
    },
    onError: (error) => {
      handleServerError(error, t('Failed to save wholesale rate'))
    },
  })

  const saveRebateMutation = useMutation({
    mutationFn: () =>
      setPlatformAgentRebate(props.agent.id, Number(rebateRate)),
    onSuccess: () => {
      toast.success(t('Rebate rate saved'))
      void queryClient.invalidateQueries({
        queryKey: ['agent-admin', 'agents'],
      })
      props.onClose()
    },
    onError: (error) => {
      handleServerError(error, t('Failed to save rebate rate'))
    },
  })

  const handleSave = () => {
    if (!isPlatformTop) {
      props.onClose()
      return
    }
    if (isAffiliate) {
      const pct = Number(rebateRate)
      if (Number.isNaN(pct) || pct < 0 || pct > 100) {
        toast.error(t('Rebate rate must be between 0 and 100'))
        return
      }
      saveRebateMutation.mutate()
      return
    }
    const numeric = Number(rate)
    if (!activeGroup) {
      toast.error(t('Select a group'))
      return
    }
    if (!numeric || numeric <= 0) {
      toast.error(t('Rate must be greater than 0'))
      return
    }
    saveCostMutation.mutate()
  }

  let dialogDescription = t(
    'Downstream tiers are priced by their direct upstream; values below are read-only for platform audit.'
  )
  if (isPlatformTop) {
    if (isAffiliate) {
      dialogDescription = t(
        'Set the rebate percentage for this platform-direct affiliate.'
      )
    } else {
      dialogDescription = t(
        'Set the wholesale discount multiplier on top of the platform group ratio (stacked discount, e.g. 0.8 = 20% off platform group price, 1.0 = same as platform group price). Raising takes effect after the configured delay.'
      )
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(isOpen) => {
        if (!isOpen) props.onClose()
      }}
      title={`${t('Pricing')} · ${props.agent.name}`}
      description={dialogDescription}
      footer={
        <>
          <Button variant='outline' onClick={props.onClose}>
            {t('Close')}
          </Button>
          {isPlatformTop && (
            <Button
              onClick={handleSave}
              disabled={
                saveCostMutation.isPending || saveRebateMutation.isPending
              }
            >
              {t('Save')}
            </Button>
          )}
        </>
      }
    >
      {isAffiliate ? (
        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='agent-admin-rebate'>{t('Rebate rate (%)')}</Label>
            <Input
              id='agent-admin-rebate'
              inputMode='decimal'
              disabled={!isPlatformTop}
              value={rebateRate}
              onChange={(event) => setRebateRate(event.target.value)}
            />
          </div>
        </div>
      ) : (
        <div className='flex flex-col gap-4'>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='agent-pricing-group'>{t('Group')}</Label>
            <Select
              value={activeGroup}
              onValueChange={(value) => {
                if (value) setGroup(value)
              }}
            >
              <SelectTrigger id='agent-pricing-group' className='w-full'>
                <SelectValue placeholder={t('Select a group')} />
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectGroup>
                  {groups.map((item) => (
                    <SelectItem key={item} value={item}>
                      {item}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>

          <div className='text-muted-foreground flex flex-col gap-1 text-sm'>
            <span>
              {t('Platform group ratio')}:{' '}
              <span className='text-foreground tabular-nums'>
                {formatRateNum(platformRatio)}
              </span>
            </span>
            <span>
              {t('Current cost rate')}:{' '}
              <span className='text-foreground tabular-nums'>
                {activeRow && activeRow.cost_rate > 0
                  ? `${formatRateNum(activeRow.cost_rate)} (${t('Effective ratio')}: ${formatRateNum(platformRatio * activeRow.cost_rate)})`
                  : '-'}
              </span>
            </span>
            <span>
              {t('My retail rate')}:{' '}
              <span className='text-foreground tabular-nums'>
                {activeRow && activeRow.sell_rate > 0
                  ? `${formatRateNum(activeRow.sell_rate)} (${t('Effective ratio')}: ${formatRateNum(platformRatio * activeRow.sell_rate)})`
                  : '-'}
              </span>
            </span>
            {activeRow && activeRow.pending_effective_at > 0 && (
              <span>
                {t('Pending cost rate')}:{' '}
                <span className='text-foreground tabular-nums'>
                  {`${formatRateNum(activeRow.pending_cost_rate)} (${t('Effective ratio')}: ${formatRateNum(platformRatio * activeRow.pending_cost_rate)})`}
                </span>
              </span>
            )}
          </div>

          {isPlatformTop && (
            <div className='flex flex-col gap-1'>
              <Label htmlFor='agent-pricing-rate'>{t('New cost rate')}</Label>
              <Input
                id='agent-pricing-rate'
                inputMode='decimal'
                value={rate}
                placeholder={t('e.g. 0.8 (stacked on platform group ratio)')}
                onChange={(event) => setRate(event.target.value)}
              />
              {draftRateNum > 0 && (
                <span className='text-muted-foreground text-xs tabular-nums'>
                  {`${t('Effective ratio')}: ${formatRateNum(platformRatio)} × ${formatRateNum(draftRateNum)} = ${formatRateNum(platformRatio * draftRateNum)}`}
                </span>
              )}
            </div>
          )}
        </div>
      )}
    </Dialog>
  )
}
