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

import { Dialog } from '@/components/dialog'
import { UserCustomRatioEditor } from '@/components/user-custom-ratio-editor'
import {
  type CustomGroupRatioRow,
  formatCustomRatioSummary,
  parseCustomGroupRatiosToRows,
  serializeCustomGroupRatios,
} from '@/lib/user-custom-ratio'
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
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'

import {
  createSubAgent,
  getMerchantSubUsers,
  getSelfPricing,
  transferMerchantSubUserQuota,
  updateMerchantSubUserRatio,
} from '../api'
import type { AgentSelf, AgentType, MerchantSubUserRow } from '../types'

interface Props {
  agent: AgentSelf
  onChanged: () => void
}

const SUB_USER_PAGE_SIZE = 20

export function AgentSubUsersPanel({ agent, onChanged }: Props) {
  const { t } = useTranslation()
  const isReseller = agent.type === 'reseller'
  const [items, setItems] = useState<MerchantSubUserRow[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [appliedKeyword, setAppliedKeyword] = useState('')

  const [transferTarget, setTransferTarget] = useState<{
    user: MerchantSubUserRow
    direction: 'credit' | 'debit'
  } | null>(null)
  const [transferAmount, setTransferAmount] = useState('')
  const [transferNote, setTransferNote] = useState('')
  const [submittingTransfer, setSubmittingTransfer] = useState(false)

  const [enrollTarget, setEnrollTarget] = useState<MerchantSubUserRow | null>(
    null
  )
  const [enrollName, setEnrollName] = useState('')
  const [enrollType, setEnrollType] = useState<AgentType>(
    isReseller ? 'reseller' : 'affiliate'
  )
  const [submittingEnroll, setSubmittingEnroll] = useState(false)

  const [ratioTarget, setRatioTarget] = useState<MerchantSubUserRow | null>(
    null
  )
  const [ratioDraft, setRatioDraft] = useState('')
  const [ratioGroupRows, setRatioGroupRows] = useState<CustomGroupRatioRow[]>(
    []
  )
  const [merchantGroups, setMerchantGroups] = useState<string[]>([])
  const [submittingRatio, setSubmittingRatio] = useState(false)

  const reload = useCallback(async () => {
    try {
      const res = await getMerchantSubUsers({
        page,
        page_size: SUB_USER_PAGE_SIZE,
        keyword: appliedKeyword,
      })
      setItems(res.items)
      setTotal(res.total)
    } catch (error) {
      handleServerError(error, t('Failed to load sub-users'))
    }
  }, [appliedKeyword, page, t])

  useEffect(() => {
    void reload()
  }, [reload])

  const handleSearch = () => {
    setPage(1)
    setAppliedKeyword(keyword.trim())
  }

  const handleTransferSubmit = async () => {
    if (!transferTarget) return
    const amount = Math.floor(Number(transferAmount))
    if (!amount || amount <= 0) {
      toast.error(t('Amount must be greater than 0'))
      return
    }
    setSubmittingTransfer(true)
    try {
      const res = await transferMerchantSubUserQuota(transferTarget.user.id, {
        amount,
        direction: transferTarget.direction,
        note: transferNote.trim(),
      })
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(
        transferTarget.direction === 'credit'
          ? t('Quota credited to sub-user')
          : t('Quota reclaimed from sub-user')
      )
      setTransferTarget(null)
      setTransferAmount('')
      setTransferNote('')
      await reload()
      onChanged()
    } catch (error) {
      handleServerError(error, t('Transfer failed'))
    } finally {
      setSubmittingTransfer(false)
    }
  }

  const openRatioDialog = async (user: MerchantSubUserRow) => {
    setRatioTarget(user)
    setRatioDraft(
      user.custom_ratio && user.custom_ratio > 0
        ? String(user.custom_ratio)
        : ''
    )
    setRatioGroupRows(parseCustomGroupRatiosToRows(user.custom_group_ratios))
    if (isReseller && merchantGroups.length === 0) {
      try {
        const rows = await getSelfPricing()
        setMerchantGroups(rows.map((r) => r.group))
      } catch {
        // ignore if pricing list fails to load
      }
    }
  }

  const handleRatioSubmit = async () => {
    if (!ratioTarget) return
    const trimmed = ratioDraft.trim()
    let numericRatio = 0
    if (trimmed !== '') {
      numericRatio = Number(trimmed)
      if (Number.isNaN(numericRatio) || numericRatio < 0) {
        toast.error(t('User custom ratio must be >= 0'))
        return
      }
    }
    const serialized = serializeCustomGroupRatios(ratioGroupRows)
    if (serialized.error) {
      toast.error(serialized.error)
      return
    }
    setSubmittingRatio(true)
    try {
      const res = await updateMerchantSubUserRatio(ratioTarget.id, {
        custom_ratio: numericRatio,
        custom_group_ratios: serialized.json,
      })
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Custom ratio saved'))
      setRatioTarget(null)
      await reload()
    } catch (error) {
      handleServerError(error, t('Failed to save custom ratio'))
    } finally {
      setSubmittingRatio(false)
    }
  }

  const handleEnrollSubmit = async () => {
    if (!enrollTarget) return
    if (!enrollName.trim()) {
      toast.error(t('Enter an agent name'))
      return
    }
    setSubmittingEnroll(true)
    try {
      const res = await createSubAgent({
        user_id: enrollTarget.id,
        type: enrollType,
        name: enrollName.trim(),
      })
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Downstream agent created'))
      setEnrollTarget(null)
      setEnrollName('')
      await reload()
      onChanged()
    } catch (error) {
      handleServerError(error, t('Failed to create agent'))
    } finally {
      setSubmittingEnroll(false)
    }
  }

  const totalPages = Math.max(1, Math.ceil(total / SUB_USER_PAGE_SIZE))

  return (
    <div className='flex flex-col gap-4'>
      <Card>
        <CardHeader>
          <CardTitle>
            {isReseller ? t('Sub-users') : t('Invited users')}
          </CardTitle>
          <CardDescription>
            {isReseller
              ? t(
                  'Users registered on your verified domains belong to your merchant site. You can credit or reclaim balance using your own available quota, or enroll them as downstream merchants/affiliates.'
                )
              : t(
                  'Users registered via your exclusive sign-up link on this site. You can credit quota from your own available balance to them for testing or top-up, or enroll them as sub-affiliates.'
                )}
          </CardDescription>
        </CardHeader>
        <CardContent className='flex flex-col gap-4'>
          <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
            <Input
              className='max-w-sm'
              value={keyword}
              placeholder={t('Search by user ID, username, or email')}
              onChange={(e) => setKeyword(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') handleSearch()
              }}
            />
            <Button variant='outline' onClick={handleSearch}>
              {t('Search')}
            </Button>
            <span className='text-muted-foreground ml-auto text-sm'>
              {t('Your available balance')}:{' '}
              <span className='text-foreground font-medium tabular-nums'>
                {formatQuotaWithCurrency(agent.user_quota)}
              </span>
            </span>
          </div>

          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('User')}</TableHead>
                <TableHead>{t('Email')}</TableHead>
                <TableHead>{t('Group')}</TableHead>
                <TableHead>{t('Balance')}</TableHead>
                <TableHead>{t('Used quota')}</TableHead>
                <TableHead>{t('Role')}</TableHead>
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((row) => (
                <TableRow key={row.id}>
                  <TableCell>
                    <div className='flex flex-col'>
                      <span className='font-medium'>{row.username}</span>
                      <span className='text-muted-foreground text-xs tabular-nums'>
                        #{row.id}
                      </span>
                    </div>
                  </TableCell>
                  <TableCell className='text-sm'>{row.email || '-'}</TableCell>
                  <TableCell className='text-sm'>
                    <div className='flex flex-wrap items-center gap-1'>
                      <span>{row.group}</span>
                      {formatCustomRatioSummary(
                        row.custom_ratio,
                        row.custom_group_ratios
                      ) && (
                        <Badge variant='outline' className='tabular-nums'>
                          {formatCustomRatioSummary(
                            row.custom_ratio,
                            row.custom_group_ratios
                          )}
                        </Badge>
                      )}
                    </div>
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuotaWithCurrency(row.quota)}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuotaWithCurrency(row.used_quota)}
                  </TableCell>
                  <TableCell>
                    {row.is_sub_agent ? (
                      <Badge variant='secondary'>
                        {row.sub_agent_type === 'reseller'
                          ? t('Reseller')
                          : t('Affiliate')}
                      </Badge>
                    ) : (
                      <span className='text-muted-foreground text-xs'>
                        {t('Customer')}
                      </span>
                    )}
                  </TableCell>
                  <TableCell className='flex flex-wrap justify-end gap-2'>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => {
                        setTransferTarget({ user: row, direction: 'credit' })
                        setTransferAmount('')
                        setTransferNote('')
                      }}
                    >
                      {t('Credit balance')}
                    </Button>
                    {isReseller && (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => void openRatioDialog(row)}
                      >
                        {t('Custom ratio')}
                      </Button>
                    )}
                    {isReseller && (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => {
                          setTransferTarget({ user: row, direction: 'debit' })
                          setTransferAmount('')
                          setTransferNote('')
                        }}
                      >
                        {t('Reclaim balance')}
                      </Button>
                    )}
                    {!row.is_sub_agent && (
                      <Button
                        size='sm'
                        variant='secondary'
                        onClick={() => {
                          setEnrollTarget(row)
                          setEnrollName(row.display_name || row.username)
                          setEnrollType(isReseller ? 'reseller' : 'affiliate')
                        }}
                      >
                        {t('Enroll as downstream')}
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              ))}
              {items.length === 0 && (
                <TableRow>
                  <TableCell colSpan={7} className='text-muted-foreground'>
                    {t('No sub-users yet')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>

          <div className='flex items-center justify-between'>
            <span className='text-muted-foreground text-xs tabular-nums'>
              {t('Total')}: {total}
            </span>
            <div className='flex items-center gap-2'>
              <Button
                size='sm'
                variant='outline'
                disabled={page <= 1}
                onClick={() => setPage((p) => p - 1)}
              >
                {t('Previous')}
              </Button>
              <span className='text-muted-foreground text-xs tabular-nums'>
                {page} / {totalPages}
              </span>
              <Button
                size='sm'
                variant='outline'
                disabled={page >= totalPages}
                onClick={() => setPage((p) => p + 1)}
              >
                {t('Next')}
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>

      {transferTarget && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setTransferTarget(null)
          }}
          title={
            transferTarget.direction === 'credit'
              ? t('Credit balance to sub-user')
              : t('Reclaim balance from sub-user')
          }
          description={`${transferTarget.user.username} (#${transferTarget.user.id}) · ${t('Current balance')}: ${formatQuotaWithCurrency(transferTarget.user.quota)}`}
          footer={
            <>
              <Button variant='outline' onClick={() => setTransferTarget(null)}>
                {t('Cancel')}
              </Button>
              <Button
                onClick={() => void handleTransferSubmit()}
                disabled={submittingTransfer}
              >
                {t('Confirm')}
              </Button>
            </>
          }
        >
          <div className='flex flex-col gap-4'>
            <div className='flex flex-col gap-1'>
              <Label htmlFor='sub-user-transfer-amount'>
                {t('Amount (quota)')}
              </Label>
              <Input
                id='sub-user-transfer-amount'
                inputMode='numeric'
                value={transferAmount}
                placeholder='500000'
                onChange={(e) => setTransferAmount(e.target.value)}
              />
              {Number(transferAmount) > 0 && (
                <span className='text-muted-foreground text-xs'>
                  ≈ {formatQuotaWithCurrency(Math.floor(Number(transferAmount)))}
                </span>
              )}
            </div>
            <div className='flex flex-col gap-1'>
              <Label htmlFor='sub-user-transfer-note'>{t('Note')}</Label>
              <Input
                id='sub-user-transfer-note'
                value={transferNote}
                placeholder={t('Optional note kept for the audit log')}
                onChange={(e) => setTransferNote(e.target.value)}
              />
            </div>
          </div>
        </Dialog>
      )}

      {ratioTarget && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setRatioTarget(null)
          }}
          title={`${t('Custom ratio')} · ${ratioTarget.username}`}
          description={t(
            'Set an exclusive discount multiplier for this customer on top of your retail rates (final rate cannot be below your wholesale cost).'
          )}
          footer={
            <>
              <Button variant='outline' onClick={() => setRatioTarget(null)}>
                {t('Cancel')}
              </Button>
              <Button
                onClick={() => void handleRatioSubmit()}
                disabled={submittingRatio}
              >
                {t('Save')}
              </Button>
            </>
          }
        >
          <UserCustomRatioEditor
            customRatio={ratioDraft}
            onCustomRatioChange={setRatioDraft}
            groupOverrides={ratioGroupRows}
            onGroupOverridesChange={setRatioGroupRows}
            availableGroups={merchantGroups}
            description={t(
              'Stacked on top of your retail multiplier for this customer (e.g. 0.9 = 10% off your retail price; cannot fall below your cost). Leave empty or 0 to use default retail price.'
            )}
          />
        </Dialog>
      )}

      {enrollTarget && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setEnrollTarget(null)
          }}
          title={t('Enroll downstream agent')}
          description={`${enrollTarget.username} (#${enrollTarget.id})`}
          footer={
            <>
              <Button variant='outline' onClick={() => setEnrollTarget(null)}>
                {t('Cancel')}
              </Button>
              <Button
                onClick={() => void handleEnrollSubmit()}
                disabled={submittingEnroll}
              >
                {t('Create')}
              </Button>
            </>
          }
        >
          <div className='flex flex-col gap-4'>
            <div className='flex flex-col gap-1'>
              <Label htmlFor='sub-user-enroll-type'>{t('Type')}</Label>
              <Select
                value={isReseller ? enrollType : 'affiliate'}
                onValueChange={(value) => {
                  if (value) setEnrollType(value as AgentType)
                }}
              >
                <SelectTrigger id='sub-user-enroll-type' className='w-full'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  <SelectGroup>
                    {isReseller && (
                      <SelectItem value='reseller'>{t('Reseller')}</SelectItem>
                    )}
                    <SelectItem value='affiliate'>{t('Affiliate')}</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className='flex flex-col gap-1'>
              <Label htmlFor='sub-user-enroll-name'>{t('Agent name')}</Label>
              <Input
                id='sub-user-enroll-name'
                value={enrollName}
                onChange={(e) => setEnrollName(e.target.value)}
              />
            </div>
          </div>
        </Dialog>
      )}
    </div>
  )
}
