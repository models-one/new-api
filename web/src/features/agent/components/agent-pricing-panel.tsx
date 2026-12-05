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
            'Your cost rate is set by your upstream and is read-only here. Set the retail rate your own customers pay; it cannot be below your cost.'
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('Group')}</TableHead>
              <TableHead>{t('My cost rate')}</TableHead>
              <TableHead>{t('Scheduled cost change')}</TableHead>
              <TableHead>{t('My retail rate')}</TableHead>
              <TableHead>{t('Spread')}</TableHead>
              <TableHead className='text-right'>{t('Actions')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => {
              const draftNum = Number(drafts[row.group])
              const effectiveSell = draftNum > 0 ? draftNum : row.sell_rate
              const spread =
                effectiveSell > 0 && row.cost_rate > 0
                  ? (effectiveSell - row.cost_rate).toFixed(4)
                  : '-'
              return (
                <TableRow key={row.group}>
                  <TableCell className='font-medium'>{row.group}</TableCell>
                  <TableCell className='tabular-nums'>
                    {row.cost_rate || '-'}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {row.pending_effective_at > 0
                      ? `${row.pending_cost_rate} @ ${new Date(row.pending_effective_at * 1000).toLocaleString()}`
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
                <TableCell colSpan={6} className='text-muted-foreground'>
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
