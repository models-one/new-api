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

import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { handleServerError } from '@/lib/handle-server-error'

import { getSelfPricing, setSellRate } from '../api'
import type { AgentPricingRow } from '../types'

function formatRateNum(value: number): string {
  return String(Number(value.toFixed(6)))
}

export function AgentPricingPanel() {
  const { t } = useTranslation()
  const [rows, setRows] = useState<AgentPricingRow[]>([])
  const [drafts, setDrafts] = useState<Record<string, string>>({})

  const reload = useCallback(async () => {
    try {
      const data = await getSelfPricing()
      setRows(data)
      const next: Record<string, string> = {}
      for (const row of data) {
        next[row.group] = row.sell_rate > 0 ? String(row.sell_rate) : ''
      }
      setDrafts(next)
    } catch (error) {
      toast.error(String(error))
    }
  }, [])

  useEffect(() => {
    void reload()
  }, [reload])

  const handleSave = async (group: string) => {
    const rate = Number(drafts[group])
    if (!rate || rate <= 0) {
      toast.error(t('Rate must be greater than 0'))
      return
    }
    try {
      const res = await setSellRate(group, rate)
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Retail rate saved'))
      await reload()
    } catch (error) {
      handleServerError(error, t('Failed to save retail rate'))
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('My pricing')}</CardTitle>
        <CardDescription>
          {t(
            'Rates here are stacked multipliers on top of the platform group ratio (e.g. 0.8 = 20% off platform group price, 1.0 = platform group parity). Your cost rate is set by your upstream; set your retail multiplier (>= cost rate).'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('Group')}</TableHead>
              <TableHead>{t('Platform group ratio')}</TableHead>
              <TableHead>{t('My cost rate')}</TableHead>
              <TableHead>{t('Scheduled cost change')}</TableHead>
              <TableHead>{t('My retail rate')}</TableHead>
              <TableHead>{t('Effective ratio')}</TableHead>
              <TableHead>{t('Spread')}</TableHead>
              <TableHead className='text-right'>{t('Actions')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => {
              const baseRatio = row.platform_group_ratio ?? 1
              const draftNum = Number(drafts[row.group])
              const effectiveSell = draftNum > 0 ? draftNum : row.sell_rate
              const effectiveFinalRatio =
                effectiveSell > 0
                  ? formatRateNum(baseRatio * effectiveSell)
                  : '-'
              const spread =
                effectiveSell > 0 && row.cost_rate > 0
                  ? formatRateNum((effectiveSell - row.cost_rate) * baseRatio)
                  : '-'
              return (
                <TableRow key={row.group}>
                  <TableCell className='font-medium'>{row.group}</TableCell>
                  <TableCell className='tabular-nums'>
                    {formatRateNum(baseRatio)}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {row.cost_rate > 0
                      ? `${formatRateNum(row.cost_rate)} (${formatRateNum(baseRatio * row.cost_rate)})`
                      : '-'}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {row.pending_effective_at > 0
                      ? `${formatRateNum(row.pending_cost_rate)} @ ${new Date(row.pending_effective_at * 1000).toLocaleString()}`
                      : '-'}
                  </TableCell>
                  <TableCell>
                    <Input
                      className='w-32'
                      inputMode='decimal'
                      placeholder={
                        row.cost_rate > 0 ? `>= ${row.cost_rate}` : ''
                      }
                      value={drafts[row.group] ?? ''}
                      onChange={(e) =>
                        setDrafts((prev) => ({
                          ...prev,
                          [row.group]: e.target.value,
                        }))
                      }
                    />
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {effectiveFinalRatio}
                  </TableCell>
                  <TableCell className='text-muted-foreground tabular-nums'>
                    {spread}
                  </TableCell>
                  <TableCell className='text-right'>
                    <Button
                      size='sm'
                      onClick={() => void handleSave(row.group)}
                    >
                      {t('Save')}
                    </Button>
                  </TableCell>
                </TableRow>
              )
            })}
            {rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={8} className='text-muted-foreground'>
                  {t(
                    'Your upstream has not assigned any wholesale rates to you yet.'
                  )}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  )
}
