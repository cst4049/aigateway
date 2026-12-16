import { useEffect, useState, type ChangeEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useTranslation } from 'react-i18next'
import { Palette, Save, Trash2 } from 'lucide-react'
import { api, ApiError } from '@/lib/api'
import { queryKeys, useBranding } from '@/lib/queries'
import { notifyError, notifySuccess } from '@/lib/notify'
import type { Branding } from '@/lib/types'
import { brandName } from '@/components/brand'
import { Badge, Button, Card, CardBody, CardHeader, Field, FieldError, Input, PageHeader, Spinner } from '@/components/ui'

const brandingSchema = z
  .object({
    platform_name_zh: z.string().trim().max(64, 'Use at most 64 characters'),
    platform_name_en: z.string().trim().max(64, 'Use at most 64 characters'),
    logo_url: z.string().trim(),
    copyright: z.string().trim().max(200, 'Use at most 200 characters'),
  })
  .refine((values) => values.platform_name_zh !== '' || values.platform_name_en !== '', {
    message: 'Enter a platform name',
    path: ['platform_name_en'],
  })

type BrandingValues = z.infer<typeof brandingSchema>

const allowedLogoTypes = ['image/png', 'image/jpeg', 'image/webp', 'image/gif', 'image/svg+xml']
const maxLogoBytes = 256 * 1024

// isLogoSrc mirrors the server rule so the preview never points at an invalid
// URL while the administrator is typing.
function isLogoSrc(value: string) {
  return value.startsWith('data:image/') || /^https?:\/\//i.test(value) || value.startsWith('/')
}

export function AdminBrandingPage() {
  const { t } = useTranslation()
  return (
    <div>
      <PageHeader
        title={t('Platform branding')}
        description={t('Set the platform name, logo and copyright shown on the public site, the sign-in page and the console.')}
      />
      <BrandingPanel />
    </div>
  )
}

// BrandingPanel is the form and live preview embedded in the System settings
// 品牌设置 tab. AdminBrandingPage keeps the standalone route for bookmarks.
export function BrandingPanel() {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const branding = useBranding()
  const [logoError, setLogoError] = useState('')

  const form = useForm<BrandingValues>({
    resolver: zodResolver(brandingSchema),
    defaultValues: { platform_name_zh: '', platform_name_en: '', logo_url: '', copyright: '' },
  })

  useEffect(() => {
    if (!branding.data) return
    form.reset({
      platform_name_zh: branding.data.platform_name_zh,
      platform_name_en: branding.data.platform_name_en,
      logo_url: branding.data.logo_url,
      copyright: branding.data.copyright,
    })
  }, [branding.data, form])

  const save = useMutation({
    mutationFn: (values: BrandingValues) => api<Branding>('/admin/branding', { method: 'PATCH', body: values }),
    onSuccess: (result) => {
      queryClient.setQueryData(queryKeys.branding, result)
      notifySuccess(t('Platform branding saved'))
    },
    onError: (error) => {
      if (error instanceof ApiError && error.fields) {
        for (const [field, message] of Object.entries(error.fields)) {
          if (field in form.getValues()) form.setError(field as keyof BrandingValues, { message })
        }
      }
      notifyError(error)
    },
  })

  async function pickLogo(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) {
      return
    }
    if (!allowedLogoTypes.includes(file.type) || file.size > maxLogoBytes) {
      setLogoError(t('Choose a PNG, JPEG, WebP, GIF or SVG image of at most 256 KB'))
      return
    }
    setLogoError('')
    const data = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result ?? ''))
      reader.onerror = () => reject(reader.error ?? new Error('read_failed'))
      reader.readAsDataURL(file)
    })
    form.setValue('logo_url', data, { shouldDirty: true, shouldValidate: true })
  }

  if (branding.isPending) {
    return <div className="flex justify-center py-20"><Spinner /></div>
  }
  if (branding.isError || !branding.data) {
    return <PageHeader title={t('Platform branding')} description={t('Could not load the platform branding.')} />
  }

  const logo = form.watch('logo_url')
  const nameZh = form.watch('platform_name_zh')
  const nameEn = form.watch('platform_name_en')
  const copyright = form.watch('copyright')
  const previewName = brandName(
    { platform_name_zh: nameZh, platform_name_en: nameEn, logo_url: logo, copyright },
    i18n.resolvedLanguage ?? i18n.language,
    t('Org Portal'),
  )
  const year = String(new Date().getFullYear())
  const previewCopyright = copyright.trim()
    ? copyright.trim().split('{year}').join(year).split('{name}').join(previewName)
    : `© ${year} ${previewName}`

  return (
    <div className="grid gap-6 xl:grid-cols-[1.4fr_1fr]">
        <Card>
          <CardHeader title={t('Brand identity')} description={t('Changes take effect immediately for every visitor.')} />
          <CardBody>
            <form className="space-y-4" onSubmit={form.handleSubmit((values) => save.mutate(values))} noValidate>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field
                  label={t('Chinese name')}
                  htmlFor="branding-name-zh"
                  hint={t('Shown when the interface is in Chinese.')}
                  error={form.formState.errors.platform_name_zh?.message ? t(form.formState.errors.platform_name_zh.message) : undefined}
                >
                  <Input id="branding-name-zh" maxLength={64} {...form.register('platform_name_zh')} />
                </Field>
                <Field
                  label={t('English name')}
                  htmlFor="branding-name-en"
                  hint={t('Shown when the interface is in English. Falls back to the other name.')}
                  error={form.formState.errors.platform_name_en?.message ? t(form.formState.errors.platform_name_en.message) : undefined}
                >
                  <Input id="branding-name-en" maxLength={64} {...form.register('platform_name_en')} />
                </Field>
              </div>

              <Field
                label={t('Logo image')}
                htmlFor="branding-logo-url"
                hint={t('Use an image URL or upload a file. Leave empty to use the default icon.')}
              >
                <div className="space-y-2">
                  <Input
                    id="branding-logo-url"
                    placeholder={t('https://example.com/logo.png')}
                    {...form.register('logo_url')}
                  />
                  <div className="flex flex-wrap items-center gap-2">
                    <Input
                      type="file"
                      accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
                      aria-label={t('Upload image')}
                      onChange={pickLogo}
                    />
                    {logo ? (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => {
                          setLogoError('')
                          form.setValue('logo_url', '', { shouldDirty: true })
                        }}
                      >
                        <Trash2 className="size-4" aria-hidden="true" />
                        {t('Remove logo')}
                      </Button>
                    ) : null}
                  </div>
                  <div className="flex items-center gap-3 rounded-xl border bg-muted/30 p-3">
                    <span className="flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-xl border bg-card">
                      {logo && isLogoSrc(logo) ? (
                        <img src={logo} alt="" className="size-full object-cover" />
                      ) : (
                        <Palette className="size-5 text-muted-foreground" aria-hidden="true" />
                      )}
                    </span>
                    <p className="text-xs text-muted-foreground">
                      {logo ? t('This image replaces the default platform icon.') : t('The default platform icon is shown.')}
                    </p>
                  </div>
                  <FieldError message={logoError} />
                </div>
              </Field>

              <Field
                label={t('Copyright')}
                htmlFor="branding-copyright"
                hint={t('Shown in the footer. Use {year} and {name} as placeholders. Leave empty for the default.')}
                error={form.formState.errors.copyright?.message ? t(form.formState.errors.copyright.message) : undefined}
              >
                <Input id="branding-copyright" maxLength={200} placeholder={t('© {year} {name}')} {...form.register('copyright')} />
              </Field>

              <Button type="submit" loading={save.isPending}>
                <Save className="size-4" aria-hidden="true" />
                {t('Save changes')}
              </Button>
            </form>
          </CardBody>
        </Card>

        <Card className="h-fit">
          <CardHeader
            title={t('Preview')}
            description={t('How the platform identity appears to visitors.')}
            actions={<Badge tone="accent">{t('Live')}</Badge>}
          />
          <CardBody className="space-y-4">
            <div className="rounded-2xl bg-sidebar p-5 text-white">
              <div className="flex items-center gap-2.5">
                <span className="flex size-10 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-indigo-500/20 text-indigo-300">
                  {logo && isLogoSrc(logo) ? (
                    <img src={logo} alt="" className="size-full object-cover" />
                  ) : (
                    <Palette className="size-5" aria-hidden="true" />
                  )}
                </span>
                <span className="min-w-0 truncate text-sm font-semibold tracking-wide">{previewName}</span>
              </div>
              <p className="mt-4 text-xs text-slate-400">{previewCopyright}</p>
            </div>
            <p className="text-xs text-muted-foreground">
              {t('The logo, names and copyright are also used on the sign-in page and in the console sidebar.')}
            </p>
          </CardBody>
        </Card>
    </div>
  )
}
