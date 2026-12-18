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
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  type CustomGroupRatioRow,
  nextCustomRatioRowId,
} from '@/lib/user-custom-ratio'

interface UserCustomRatioEditorProps {
  customRatio: string
  onCustomRatioChange: (value: string) => void
  groupOverrides: CustomGroupRatioRow[]
  onGroupOverridesChange: (rows: CustomGroupRatioRow[]) => void
  availableGroups: string[]
  description?: string
}

export function UserCustomRatioEditor({
  customRatio,
  onCustomRatioChange,
  groupOverrides,
  onGroupOverridesChange,
  availableGroups,
  description,
}: UserCustomRatioEditorProps) {
  const { t } = useTranslation()

  const handleAddRow = () => {
    const used = new Set(groupOverrides.map((r) => r.group))
    const nextGroup = availableGroups.find((g) => !used.has(g)) ?? ''
    onGroupOverridesChange([
      ...groupOverrides,
      { id: nextCustomRatioRowId(), group: nextGroup, rate: '' },
    ])
  }

  return (
    <div className='flex flex-col gap-3'>
      <div className='flex flex-col gap-1'>
        <Label htmlFor='user-custom-ratio'>
          {t('User custom ratio multiplier')}
        </Label>
        <Input
          id='user-custom-ratio'
          inputMode='decimal'
          value={customRatio}
          placeholder={t('Empty or 0 = no discount (1.0), e.g. 0.85')}
          onChange={(e) => onCustomRatioChange(e.target.value)}
        />
        <span className='text-muted-foreground text-xs'>
          {description ??
            t(
              'Stacked on top of the effective group ratio for this user (e.g. 0.85 = 15% off across all groups). Leave empty or 0 to disable.'
            )}
        </span>
      </div>

      <div className='flex flex-col gap-2'>
        <div className='flex items-center justify-between'>
          <Label>{t('Per-group ratio overrides (optional)')}</Label>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={handleAddRow}
          >
            <Plus className='mr-1 h-3.5 w-3.5' />
            {t('Add group override')}
          </Button>
        </div>

        {groupOverrides.map((row) => (
          <div key={row.id} className='flex items-center gap-2'>
            {availableGroups.length > 0 ? (
              <select
                className='border-input bg-background h-9 min-w-0 flex-1 rounded-md border px-2 text-sm'
                value={row.group}
                onChange={(e) =>
                  onGroupOverridesChange(
                    groupOverrides.map((item) =>
                      item.id === row.id
                        ? { ...item, group: e.target.value }
                        : item
                    )
                  )
                }
              >
                <option value=''>{t('Select a group')}</option>
                {availableGroups.map((g) => (
                  <option key={g} value={g}>
                    {g}
                  </option>
                ))}
                {row.group && !availableGroups.includes(row.group) && (
                  <option value={row.group}>{row.group}</option>
                )}
              </select>
            ) : (
              <Input
                className='min-w-0 flex-1'
                placeholder={t('Group')}
                value={row.group}
                onChange={(e) =>
                  onGroupOverridesChange(
                    groupOverrides.map((item) =>
                      item.id === row.id
                        ? { ...item, group: e.target.value }
                        : item
                    )
                  )
                }
              />
            )}
            <Input
              className='w-28'
              inputMode='decimal'
              placeholder='0.8'
              value={row.rate}
              onChange={(e) =>
                onGroupOverridesChange(
                  groupOverrides.map((item) =>
                    item.id === row.id
                      ? { ...item, rate: e.target.value }
                      : item
                  )
                )
              }
            />
            <Button
              type='button'
              size='icon'
              variant='ghost'
              onClick={() =>
                onGroupOverridesChange(
                  groupOverrides.filter((item) => item.id !== row.id)
                )
              }
            >
              <Trash2 className='h-4 w-4' />
            </Button>
          </div>
        ))}
        {groupOverrides.length > 0 && (
          <span className='text-muted-foreground text-xs'>
            {t(
              'Per-group override takes precedence over the global user multiplier for that specific group.'
            )}
          </span>
        )}
      </div>
    </div>
  )
}
