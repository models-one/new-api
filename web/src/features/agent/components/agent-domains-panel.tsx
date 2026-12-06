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
import { Copy, Plus, Trash2, Upload } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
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
import { Textarea } from '@/components/ui/textarea'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { handleServerError } from '@/lib/handle-server-error'

import {
  bindAgentDomain,
  getAgentDnsServerInfo,
  getAgentDomains,
  unbindAgentDomain,
  updateAgentDomainBranding,
  uploadAgentLogo,
  verifyAgentDomain,
} from '../api'
import type {
  AgentAnnouncementItem,
  AgentDnsServerInfo,
  AgentDomain,
} from '../types'

interface AnnouncementDraftItem extends AgentAnnouncementItem {
  _key: string
}

let announcementKeySeq = 0
function nextAnnouncementKey(): string {
  announcementKeySeq += 1
  return `ann-${announcementKeySeq}`
}

const MULTI_LABEL_PUBLIC_SUFFIXES = new Set([
  'com.cn',
  'net.cn',
  'org.cn',
  'gov.cn',
  'ac.cn',
  'com.hk',
  'com.tw',
  'co.uk',
  'org.uk',
  'co.jp',
  'com.au',
  'com.sg',
])

function getDnsRecordHostHints(domain: string): {
  recordHost: string
  txtHost: string
} {
  const parts = domain.toLowerCase().split('.').filter(Boolean)
  if (parts.length <= 2) {
    return { recordHost: '@', txtHost: '_domain-verify' }
  }
  const lastTwo = `${parts.at(-2) ?? ''}.${parts.at(-1) ?? ''}`
  const rootLabelCount = MULTI_LABEL_PUBLIC_SUFFIXES.has(lastTwo) ? 3 : 2
  if (parts.length <= rootLabelCount) {
    return { recordHost: '@', txtHost: '_domain-verify' }
  }
  const subPrefix = parts.slice(0, parts.length - rootLabelCount).join('.')
  return {
    recordHost: subPrefix,
    txtHost: `_domain-verify.${subPrefix}`,
  }
}

function parseAnnouncements(raw: string): AnnouncementDraftItem[] {
  if (!raw?.trim()) return []
  try {
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return parsed.map((item) => ({
        _key: nextAnnouncementKey(),
        title: String(item.title ?? ''),
        content: String(item.content ?? ''),
        publishDate: item.publishDate ? String(item.publishDate) : '',
        type: item.type ?? 'default',
      }))
    }
  } catch {
    // ignore invalid json
  }
  return []
}

export function AgentDomainsPanel() {
  const { t } = useTranslation()
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const [domains, setDomains] = useState<AgentDomain[]>([])
  const [dnsInfo, setDnsInfo] = useState<AgentDnsServerInfo | null>(null)
  const [domain, setDomain] = useState('')
  const [editing, setEditing] = useState<AgentDomain | null>(null)
  const [uploadingLogo, setUploadingLogo] = useState(false)

  const [siteName, setSiteName] = useState('')
  const [siteLogo, setSiteLogo] = useState('')
  const [brandColor, setBrandColor] = useState('')
  const [customCss, setCustomCss] = useState('')
  const [homeContent, setHomeContent] = useState('')
  const [footerHtml, setFooterHtml] = useState('')
  const [notice, setNotice] = useState('')
  const [announcements, setAnnouncements] = useState<AnnouncementDraftItem[]>(
    []
  )
  const [docsLink, setDocsLink] = useState('')
  const [purchaseUrl, setPurchaseUrl] = useState('')
  const [seoTitle, setSeoTitle] = useState('')
  const [seoDescription, setSeoDescription] = useState('')
  const [seoKeywords, setSeoKeywords] = useState('')

  const reload = useCallback(async () => {
    try {
      const [rows, info] = await Promise.all([
        getAgentDomains(),
        getAgentDnsServerInfo(),
      ])
      setDomains(rows)
      setDnsInfo(info)
    } catch (error) {
      toast.error(String(error))
    }
  }, [])

  useEffect(() => {
    void reload()
  }, [reload])

  const openBrandingEditor = (row: AgentDomain) => {
    setEditing(row)
    setSiteName(row.site_name ?? '')
    setSiteLogo(row.site_logo ?? '')
    setBrandColor(row.brand_color ?? '')
    setCustomCss(row.custom_css ?? '')
    setHomeContent(row.home_content ?? '')
    setFooterHtml(row.footer_html ?? '')
    setNotice(row.notice ?? '')
    setAnnouncements(parseAnnouncements(row.announcements))
    setDocsLink(row.docs_link ?? '')
    setPurchaseUrl(row.purchase_url ?? '')
    setSeoTitle(row.seo_title ?? '')
    setSeoDescription(row.seo_description ?? '')
    setSeoKeywords(row.seo_keywords ?? '')
  }

  const handleBind = async () => {
    if (!domain.trim()) return
    try {
      const res = await bindAgentDomain(domain.trim())
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Domain bound. Add the TXT record, then verify.'))
      setDomain('')
      await reload()
    } catch (error) {
      handleServerError(error, t('Failed to bind domain'))
    }
  }

  const handleVerify = async (row: AgentDomain) => {
    try {
      const res = await verifyAgentDomain(row.id)
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Domain verified'))
      await reload()
    } catch (error) {
      handleServerError(error, t('Domain verification failed'))
    }
  }

  const handleUnbind = async (row: AgentDomain) => {
    try {
      const res = await unbindAgentDomain(row.id)
      if (!res.success) {
        toast.error(res.message)
        return
      }
      if (editing?.id === row.id) {
        setEditing(null)
      }
      toast.success(t('Domain unbound'))
      await reload()
    } catch (error) {
      handleServerError(error, t('Failed to unbind domain'))
    }
  }

  const handleLogoFileChange = async (
    event: React.ChangeEvent<HTMLInputElement>
  ) => {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    setUploadingLogo(true)
    try {
      const res = await uploadAgentLogo(file)
      if (!res.success) {
        toast.error(res.message)
        return
      }
      setSiteLogo(res.data.url)
      toast.success(t('Logo uploaded'))
    } catch (error) {
      handleServerError(error, t('Failed to upload logo'))
    } finally {
      setUploadingLogo(false)
    }
  }

  const handleSaveBranding = async () => {
    if (!editing) return
    try {
      const cleanAnns: AgentAnnouncementItem[] = announcements
        .filter((item) => item.title.trim() || item.content.trim())
        .map(({ title, content, publishDate, type }) => ({
          title,
          content,
          publishDate,
          type,
        }))
      const res = await updateAgentDomainBranding(editing.id, {
        site_name: siteName,
        site_logo: siteLogo,
        brand_color: brandColor,
        custom_css: customCss,
        home_content: homeContent,
        footer_html: footerHtml,
        notice,
        announcements: cleanAnns.length > 0 ? JSON.stringify(cleanAnns) : '',
        docs_link: docsLink,
        purchase_url: purchaseUrl,
        seo_title: seoTitle,
        seo_description: seoDescription,
        seo_keywords: seoKeywords,
      })
      if (!res.success) {
        toast.error(res.message)
        return
      }
      toast.success(t('Branding saved'))
      setEditing(null)
      await reload()
    } catch (error) {
      handleServerError(error, t('Failed to save branding'))
    }
  }

  return (
    <div className='flex flex-col gap-4'>
      <Card>
        <CardHeader>
          <CardTitle>{t('Site domains')}</CardTitle>
          <CardDescription>
            {t(
              'Point your domain here via CNAME record (recommended; A record also works), then prove ownership with the TXT record. Users registered on your verified domain belong exclusively to your merchant site.'
            )}
            {dnsInfo?.server_target
              ? ` (${dnsInfo.recommended_record ?? 'CNAME'}: ${dnsInfo.server_target})`
              : ''}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Domain')}</TableHead>
                <TableHead>{t('Site name')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead>{t('TXT record')}</TableHead>
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {domains.map((row) => (
                <TableRow key={row.id}>
                  <TableCell className='font-medium'>{row.domain}</TableCell>
                  <TableCell>{row.site_name || '-'}</TableCell>
                  <TableCell>
                    <Badge variant={row.verified ? 'default' : 'secondary'}>
                      {row.verified
                        ? t('Verified')
                        : t('Pending verification')}
                    </Badge>
                  </TableCell>
                  <TableCell className='font-mono text-xs'>
                    {row.verified ? (
                      '-'
                    ) : (
                      <div className='flex flex-col gap-1'>
                        <span className='text-muted-foreground'>
                          {`${dnsInfo?.recommended_record ?? 'CNAME'}: ${getDnsRecordHostHints(row.domain).recordHost} -> ${dnsInfo?.server_target || 'models.one'}`}
                        </span>
                        <span className='text-muted-foreground'>
                          TXT: {getDnsRecordHostHints(row.domain).txtHost}
                        </span>
                        <div className='flex items-center gap-1.5'>
                          <span className='select-all break-all'>
                            {row.verify_token}
                          </span>
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-6 px-1.5'
                            onClick={() => {
                              void copyToClipboard(row.verify_token).then(
                                (ok) => {
                                  if (ok) {
                                    toast.success(t('Copied'))
                                  } else {
                                    toast.error(t('Copy failed'))
                                  }
                                }
                              )
                            }}
                          >
                            <Copy className='h-3.5 w-3.5' />
                          </Button>
                        </div>
                      </div>
                    )}
                  </TableCell>
                  <TableCell className='flex justify-end gap-2'>
                    {!row.verified && (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => void handleVerify(row)}
                      >
                        {t('Verify')}
                      </Button>
                    )}
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => openBrandingEditor(row)}
                    >
                      {t('Branding & Notice')}
                    </Button>
                    <Button
                      size='sm'
                      variant='destructive'
                      onClick={() => void handleUnbind(row)}
                    >
                      {t('Unbind')}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
              {domains.length === 0 && (
                <TableRow>
                  <TableCell colSpan={5} className='text-muted-foreground'>
                    {t('No domains bound yet')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>

          <div className='mt-4 flex flex-col gap-3 sm:flex-row sm:items-end'>
            <div className='flex flex-col gap-1'>
              <Label htmlFor='new-domain'>{t('Domain')}</Label>
              <Input
                id='new-domain'
                className='sm:w-72'
                placeholder='example.com / api.example.com'
                value={domain}
                onChange={(e) => setDomain(e.target.value)}
              />
            </div>
            <Button onClick={() => void handleBind()}>{t('Bind')}</Button>
          </div>
        </CardContent>
      </Card>

      {editing && (
        <Card>
          <CardHeader>
            <CardTitle>
              {t('Branding & Notice')} · {editing.domain}
            </CardTitle>
            <CardDescription>
              {t(
                'Customize brand identity, announcements, documentation link, and purchase link for visitors on this domain.'
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className='flex flex-col gap-5'>
            <div className='grid grid-cols-1 gap-4 md:grid-cols-3'>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-site-name'>{t('Site name')}</Label>
                <Input
                  id='brand-site-name'
                  value={siteName}
                  placeholder='My AI Gateway'
                  onChange={(e) => setSiteName(e.target.value)}
                />
              </div>

              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-logo'>{t('Logo')}</Label>
                <div className='flex items-center gap-2'>
                  <Input
                    id='brand-logo'
                    value={siteLogo}
                    placeholder='/agent-assets/... or https://...'
                    onChange={(e) => setSiteLogo(e.target.value)}
                  />
                  <input
                    ref={fileInputRef}
                    type='file'
                    accept='image/png,image/jpeg,image/webp'
                    className='hidden'
                    onChange={(e) => void handleLogoFileChange(e)}
                  />
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    disabled={uploadingLogo}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <Upload className='mr-1 h-4 w-4' />
                    {t('Upload')}
                  </Button>
                </div>
              </div>

              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-color'>{t('Brand color')}</Label>
                <Input
                  id='brand-color'
                  value={brandColor}
                  placeholder='#2563eb'
                  onChange={(e) => setBrandColor(e.target.value)}
                />
              </div>
            </div>

            <div className='grid grid-cols-1 gap-4 md:grid-cols-2'>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-docs-link'>
                  {t('Documentation URL')}
                </Label>
                <Input
                  id='brand-docs-link'
                  value={docsLink}
                  placeholder='https://docs.example.com'
                  onChange={(e) => setDocsLink(e.target.value)}
                />
              </div>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-purchase-url'>
                  {t('Purchase / Top-up guide URL')}
                </Label>
                <Input
                  id='brand-purchase-url'
                  value={purchaseUrl}
                  placeholder='https://shop.example.com'
                  onChange={(e) => setPurchaseUrl(e.target.value)}
                />
              </div>
            </div>

            <div className='flex flex-col gap-1'>
              <Label htmlFor='brand-notice'>{t('Site notice')}</Label>
              <Textarea
                id='brand-notice'
                rows={3}
                value={notice}
                placeholder={t(
                  'Popup / top notice displayed exclusively to users on this domain (Markdown supported).'
                )}
                onChange={(e) => setNotice(e.target.value)}
              />
            </div>

            <div className='flex flex-col gap-2'>
              <div className='flex items-center justify-between'>
                <Label>{t('Site announcements')}</Label>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() =>
                    setAnnouncements((prev) => [
                      ...prev,
                      {
                        _key: nextAnnouncementKey(),
                        title: '',
                        content: '',
                        publishDate: new Date().toISOString().slice(0, 10),
                        type: 'default',
                      },
                    ])
                  }
                >
                  <Plus className='mr-1 h-3.5 w-3.5' />
                  {t('Add announcement')}
                </Button>
              </div>
              {announcements.map((item) => (
                <div
                  key={item._key}
                  className='grid grid-cols-1 gap-2 rounded-md border p-3 md:grid-cols-12'
                >
                  <Input
                    className='md:col-span-3'
                    placeholder={t('Title')}
                    value={item.title}
                    onChange={(e) =>
                      setAnnouncements((prev) =>
                        prev.map((row) =>
                          row._key === item._key
                            ? { ...row, title: e.target.value }
                            : row
                        )
                      )
                    }
                  />
                  <Input
                    className='md:col-span-4'
                    placeholder={t('Content')}
                    value={item.content}
                    onChange={(e) =>
                      setAnnouncements((prev) =>
                        prev.map((row) =>
                          row._key === item._key
                            ? { ...row, content: e.target.value }
                            : row
                        )
                      )
                    }
                  />
                  <select
                    className='border-input bg-background h-9 rounded-md border px-2 text-sm md:col-span-2'
                    value={item.type ?? 'default'}
                    onChange={(e) =>
                      setAnnouncements((prev) =>
                        prev.map((row) =>
                          row._key === item._key
                            ? {
                                ...row,
                                type: e.target
                                  .value as AgentAnnouncementItem['type'],
                              }
                            : row
                        )
                      )
                    }
                  >
                    <option value='default'>{t('Default')}</option>
                    <option value='ongoing'>{t('Ongoing')}</option>
                    <option value='warning'>{t('Warning')}</option>
                    <option value='important'>{t('Important')}</option>
                  </select>
                  <Input
                    className='md:col-span-2'
                    placeholder='YYYY-MM-DD'
                    value={item.publishDate ?? ''}
                    onChange={(e) =>
                      setAnnouncements((prev) =>
                        prev.map((row) =>
                          row._key === item._key
                            ? { ...row, publishDate: e.target.value }
                            : row
                        )
                      )
                    }
                  />
                  <div className='flex items-center justify-end md:col-span-1'>
                    <Button
                      type='button'
                      size='icon'
                      variant='ghost'
                      onClick={() =>
                        setAnnouncements((prev) =>
                          prev.filter((row) => row._key !== item._key)
                        )
                      }
                    >
                      <Trash2 className='h-4 w-4' />
                    </Button>
                  </div>
                </div>
              ))}
            </div>

            <div className='grid grid-cols-1 gap-4 md:grid-cols-2'>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-home-content'>
                  {t('Custom home content')}
                </Label>
                <Textarea
                  id='brand-home-content'
                  rows={3}
                  value={homeContent}
                  placeholder={t(
                    'Leave empty to keep the default branded landing page. Fill Markdown or full HTML only to replace the entire home page.'
                  )}
                  onChange={(e) => setHomeContent(e.target.value)}
                />
              </div>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-custom-css'>{t('Custom CSS')}</Label>
                <Textarea
                  id='brand-custom-css'
                  rows={3}
                  value={customCss}
                  onChange={(e) => setCustomCss(e.target.value)}
                />
              </div>
            </div>

            <div className='grid grid-cols-1 gap-4 md:grid-cols-3'>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-seo-title'>{t('SEO title')}</Label>
                <Input
                  id='brand-seo-title'
                  value={seoTitle}
                  onChange={(e) => setSeoTitle(e.target.value)}
                />
              </div>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-seo-desc'>{t('SEO description')}</Label>
                <Input
                  id='brand-seo-desc'
                  value={seoDescription}
                  onChange={(e) => setSeoDescription(e.target.value)}
                />
              </div>
              <div className='flex flex-col gap-1'>
                <Label htmlFor='brand-seo-keywords'>{t('SEO keywords')}</Label>
                <Input
                  id='brand-seo-keywords'
                  value={seoKeywords}
                  onChange={(e) => setSeoKeywords(e.target.value)}
                />
              </div>
            </div>

            <div className='flex flex-col gap-1'>
              <Label htmlFor='brand-footer'>{t('Footer HTML')}</Label>
              <Input
                id='brand-footer'
                value={footerHtml}
                onChange={(e) => setFooterHtml(e.target.value)}
              />
            </div>

            <div className='flex items-center gap-2'>
              <Button onClick={() => void handleSaveBranding()}>
                {t('Save')}
              </Button>
              <Button variant='outline' onClick={() => setEditing(null)}>
                {t('Cancel')}
              </Button>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
