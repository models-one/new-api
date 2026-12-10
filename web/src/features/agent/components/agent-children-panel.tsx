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
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { handleServerError } from '@/lib/handle-server-error'

import {
  createSubAgent,
  getChildAgents,
  getChildPricing,
  getSelfPricing,
  setChildCostRate,
  setChildRebateRate,
} from '../api'
import {
  AGENT_STATUS,
  type AgentChild,
  type AgentChildPricingRow,
  type AgentPricingRow,
  type AgentSelf,
  type AgentType,
} from '../types'

interface Props {
  agent: AgentSelf
  onChanged: () => void
}

function formatRateNum(value: number): string {
  return String(Number(value.toFixed(6)))
}

export function AgentChildrenPanel({ agent, onChanged }: Props) {
  const { t } = useTranslation()
  const canOpenReseller = agent.type === 'reseller'
  const [children, setChildren] = useState<AgentChild[]>([])
  const [selected, setSelected] = useState<AgentChild | null>(null)
  const [pricing, setPricing] = useState<AgentChildPricingRow[]>([])
  const [selfPricing, setSelfPricing] = useState<AgentPricingRow[]>([])
  const [bulkSaving, setBulkSaving] = useState(false)
  const [rebateChild, setRebateChild] = useState<AgentChild | null>(null)
  const [rebateRateInput, setRebateRateInput] = useState('')
  const [userId, setUserId] = useState('')
  const [name, setName] = useState('')
  const [type, setType] = useState<AgentType>(
    canOpenReseller ? 'reseller' : 'affiliate'
  )
  const [group, setGroup] = useState('')
  const [rate, setRate] = useState('')

  const reload = useCallback(async () => {
    try {
      setChildren(await getChildAgents())
    } catch (error) {
      toast.error(String(error))
    }
  }, [])

  useEffect(() => {
    void reload()
  }, [reload])

  const openPricing = async (child: AgentChild) => {
    setRebateChild(null)
    setSelected(child)
    try {
      const [childRows, ownRows] = await Promise.all([
        getChildPricing(child.id),
        getSelfPricing(),
      ])
      setPricing(childRows)
      setSelfPricing(ownRows)
      if (ownRows.length > 0 && !ownRows.some((row) => row.group === group)) {
        setGroup(ownRows[0].group)
      }
    } catch (error) {
      toast.error(String(error))
    }
  }

  const handleCreate = async () => {
    const id = Number(userId)
    if (!id || !name.trim()) {
      toast.error(t('Please fill in the user ID and agent name'))
      return
    }
    try {
      const res = await createSubAgent({
        user_id: id,
        type: canOpenReseller ? type : 'affiliate',
        name: name.trim(),
      })
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Downstream agent created'))
      setUserId('')
      setName('')
      await reload()
      onChanged()
    } catch (error) {
      handleServerError(error, t('Failed to create agent'))
    }
  }

  const handleSetCost = async () => {
    if (!selected) return
    if (!group.trim()) {
      toast.error(t('Select a group'))
      return
    }
    const value = Number(rate)
    if (!value || value <= 0) {
      toast.error(t('Rate must be greater than 0'))
      return
    }
    try {
      const res = await setChildCostRate(selected.id, group, value)
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Wholesale rate saved'))
      setRate('')
      setPricing(await getChildPricing(selected.id))
    } catch (error) {
      handleServerError(error, t('Failed to save wholesale rate'))
    }
  }

  const handleApplyAllGroups = async () => {
    if (!selected) return
    if (selfPricing.length === 0) {
      toast.error(t('Your upstream has not assigned any wholesale rates to you yet.'))
      return
    }
    const value = Number(rate)
    if (!value || value <= 0) {
      toast.error(t('Rate must be greater than 0'))
      return
    }
    setBulkSaving(true)
    try {
      for (const row of selfPricing) {
        const res = await setChildCostRate(selected.id, row.group, value)
        if (!res.success) {
          toast.error(`${row.group}: ${res.message}`)
          setPricing(await getChildPricing(selected.id))
          return
        }
      }
      toast.success(t('Wholesale rates applied to all groups'))
      setRate('')
      setPricing(await getChildPricing(selected.id))
    } catch (error) {
      handleServerError(error, t('Failed to save wholesale rate'))
    } finally {
      setBulkSaving(false)
    }
  }

  const handleSaveRebate = async () => {
    if (!rebateChild) return
    const pct = Number(rebateRateInput)
    if (Number.isNaN(pct) || pct < 0 || pct > 100) {
      toast.error(t('Rebate rate must be between 0 and 100'))
      return
    }
    try {
      const res = await setChildRebateRate(rebateChild.id, pct)
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Rebate rate saved'))
      setRebateChild(null)
      await reload()
    } catch (error) {
      handleServerError(error, t('Failed to save rebate rate'))
    }
  }

  return (
    <div className='flex flex-col gap-4'>
      <Card>
        <CardHeader>
          <CardTitle>{t('Direct downstream')}</CardTitle>
          <CardDescription>
            {t(
              'Unlimited downstream tiers are supported. You only see and manage your direct downstream; their own downstream remains private.'
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Name')}</TableHead>
                <TableHead>{t('Owner')}</TableHead>
                <TableHead>{t('Type')}</TableHead>
                <TableHead>{t('Tier')}</TableHead>
                <TableHead>{t('Rebate rate')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {children.map((child) => (
                <TableRow key={child.id}>
                  <TableCell>{child.name}</TableCell>
                  <TableCell>
                    {child.owner_username} (#{child.owner_user_id})
                  </TableCell>
                  <TableCell>
                    {child.type === 'reseller' ? t('Reseller') : t('Affiliate')}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    L{(child.level ?? agent.level + 1) + 1}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {child.type === 'affiliate'
                      ? `${child.rebate_rate_percent}%`
                      : '-'}
                  </TableCell>
                  <TableCell>
                    <Badge
                      variant={
                        child.status === AGENT_STATUS.ACTIVE
                          ? 'default'
                          : 'secondary'
                      }
                    >
                      {child.status === AGENT_STATUS.ACTIVE
                        ? t('Active')
                        : t('Frozen')}
                    </Badge>
                  </TableCell>
                  <TableCell className='text-right'>
                    {child.type === 'reseller' ? (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => void openPricing(child)}
                      >
                        {t('Wholesale rates')}
                      </Button>
                    ) : (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => {
                          setSelected(null)
                          setRebateChild(child)
                          setRebateRateInput(String(child.rebate_rate_percent))
                        }}
                      >
                        {t('Set rebate')}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
              {children.length === 0 && (
                <TableRow>
                  <TableCell colSpan={7} className='text-muted-foreground'>
                    {t('No downstream agents yet')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      {selected && (
        <Card>
          <CardHeader>
            <CardTitle>
              {t('Wholesale rates for')} {selected.name}
            </CardTitle>
            <CardDescription>
              {t(
                'Wholesale rates are stacked multipliers on top of the platform group ratio (cannot be lower than your own cost multiplier). Lowering takes effect immediately; raising is delayed.'
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className='flex flex-col gap-4'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('Group')}</TableHead>
                  <TableHead>{t('Platform group ratio')}</TableHead>
                  <TableHead>{t('Current rate')}</TableHead>
                  <TableHead>{t('Effective ratio')}</TableHead>
                  <TableHead>{t('Pending rate')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {pricing.map((row) => {
                  const baseRatio = row.platform_group_ratio ?? 1
                  return (
                    <TableRow key={row.group}>
                      <TableCell>{row.group}</TableCell>
                      <TableCell className='tabular-nums'>
                        {formatRateNum(baseRatio)}
                      </TableCell>
                      <TableCell className='tabular-nums'>
                        {formatRateNum(row.cost_rate)}
                      </TableCell>
                      <TableCell className='tabular-nums'>
                        {formatRateNum(baseRatio * row.cost_rate)}
                      </TableCell>
                      <TableCell className='tabular-nums'>
                        {row.pending_effective_at > 0
                          ? `${formatRateNum(row.pending_cost_rate)} (${ new Date(row.pending_effective_at * 1000).toLocaleString() })`
                          : '-'}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
            <div className='flex flex-col gap-3 sm:flex-row sm:items-end'>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='child-group'>{t('Group')}</Label>
                {selfPricing.length > 0 ? (
                  <select
                    id='child-group'
                    className='border-input bg-background h-9 min-w-52 rounded-md border px-3 text-sm'
                    value={group}
                    onChange={(e) => setGroup(e.target.value)}
                  >
                    {selfPricing.map((item) => (
                      <option key={item.group} value={item.group}>
                        {item.group}
                      </option>
                    ))}
                  </select>
                ) : (
                  <Input
                    id='child-group'
                    value={group}
                    onChange={(e) => setGroup(e.target.value)}
                  />
                )}
              </div>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='child-rate'>{t('Wholesale rate')}</Label>
                <Input
                  id='child-rate'
                  inputMode='decimal'
                  value={rate}
                  onChange={(e) => setRate(e.target.value)}
                />
              </div>
              <Button
                disabled={bulkSaving}
                onClick={() => void handleSetCost()}
              >
                {t('Save')}
              </Button>
              {selfPricing.length > 1 && (
                <Button
                  variant='outline'
                  disabled={bulkSaving}
                  onClick={() => void handleApplyAllGroups()}
                >
                  {t('Apply to all groups')}
                </Button>
              )}
            </div>
          </CardContent>
        </Card>
      )}

      {rebateChild && (
        <Card>
          <CardHeader>
            <CardTitle>
              {t('Rebate rate')} · {rebateChild.name}
            </CardTitle>
            <CardDescription>
              {t(
                'Percentage of your own margin/pool shared with this direct affiliate (0–100%).'
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className='flex flex-col gap-3 sm:flex-row sm:items-end'>
            <div className='flex flex-col gap-1'>
              <Label htmlFor='child-rebate-rate'>
                {t('Rebate rate (%)')}
              </Label>
              <Input
                id='child-rebate-rate'
                inputMode='decimal'
                value={rebateRateInput}
                onChange={(e) => setRebateRateInput(e.target.value)}
              />
            </div>
            <Button onClick={() => void handleSaveRebate()}>{t('Save')}</Button>
            <Button variant='outline' onClick={() => setRebateChild(null)}>
              {t('Cancel')}
            </Button>
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader>
          <CardTitle>{t('Enroll downstream agent')}</CardTitle>
          <CardDescription>
            {canOpenReseller
              ? t('Only users registered under your site can be enrolled.')
              : t(
                  'Invite users with your referral code first, then enroll them as your sub-affiliates.'
                )}
          </CardDescription>
        </CardHeader>
        <CardContent className='flex flex-col gap-3 sm:flex-row sm:items-end'>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='sub-user-id'>{t('User ID')}</Label>
            <Input
              id='sub-user-id'
              value={userId}
              onChange={(e) => setUserId(e.target.value)}
            />
          </div>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='sub-name'>{t('Agent name')}</Label>
            <Input
              id='sub-name'
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          {canOpenReseller && (
            <div className='flex flex-col gap-1'>
              <Label htmlFor='sub-type'>{t('Type')}</Label>
              <select
                id='sub-type'
                className='border-input bg-background h-9 rounded-md border px-3 text-sm'
                value={type}
                onChange={(e) => setType(e.target.value as AgentType)}
              >
                <option value='reseller'>{t('Reseller')}</option>
                <option value='affiliate'>{t('Affiliate')}</option>
              </select>
            </div>
          )}
          <Button onClick={() => void handleCreate()}>{t('Enroll')}</Button>
        </CardContent>
      </Card>
    </div>
  )
}
