// The logo of an account or of a payee: found on a web site, else a picture of one's own.
import { ImageUp, Search, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, ApiError } from '../api/client'
import { useSession } from '../auth/session'
import { Button } from './Button'
import { Disc } from './Disc'
import { ErrorMessage } from './ErrorMessage'
import { Field } from './Field'
import { useAction } from './useAction'

export const logoUrl = (space: string, logo: string | undefined) => (logo ? `/api/v1/spaces/${space}/logos/${logo}` : undefined)

const largest = 192

/** The picture redrawn as a PNG of at most 192 px a side, in base64. */
async function toPng(file: Blob): Promise<string> {
  // Not through an <img>: the policy of the page forbids data: and blob: pictures.
  const image = await createImageBitmap(file).catch(() => {
    throw new ApiError(422, 'image_invalid')
  })
  const scale = Math.min(1, largest / Math.max(image.width, image.height))
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.round(image.width * scale))
  canvas.height = Math.max(1, Math.round(image.height * scale))
  canvas.getContext('2d')!.drawImage(image, 0, 0, canvas.width, canvas.height)
  image.close()
  return canvas.toDataURL('image/png').split(',')[1]
}

type Props = {
  of: 'accounts' | 'payees'
  id: string
  /** Its initial shows while there is no logo. */
  name: string
  /** The label of the site field. */
  label: string
  logo?: string
  site?: string
  /** After a change, so that the caller reads the new logo. */
  onChange: () => unknown
}

export function LogoPicker({ of, id, name, label, logo, site, onChange }: Props) {
  const { t } = useTranslation()
  const { space } = useSession()
  const [text, setText] = useState(site ?? '')
  const [notFound, setNotFound] = useState(false)
  const { busy, error, run } = useAction()
  const path = of === 'accounts' ? '/spaces/{space}/accounts/{id}/logo' : '/spaces/{space}/payees/{id}/logo'
  const params = { path: { space: space.id, id } }

  async function put(body: { site: string } | { image: string }) {
    try {
      await api.PUT(path, { params, body })
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === 'logo_not_found') setNotFound(true)
      throw failure
    }
    setNotFound(false)
    await onChange()
  }

  return (
    <div className="logo-picker">
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (!busy) void run(() => put({ site: text.trim() }))
        }}
      >
        <div className="logo-site">
          <Disc name={name} logo={logoUrl(space.id, logo)} />
          <Field
            label={label}
            hint={t('logoHint')}
            value={text}
            onChange={setText}
            isRequired
            maxLength={2000}
            autoComplete="off"
            inputProps={{ inputMode: 'url', autoCapitalize: 'none', spellCheck: false }}
          />
        </div>
        <Button type="submit" isPending={busy}>
          <Search aria-hidden="true" />
          {t('logoSearch')}
        </Button>
      </form>
      <ErrorMessage error={error} />
      {notFound && (
        <label className="button plain file">
          <ImageUp aria-hidden="true" />
          {t('logoImage')}
          <input
            type="file"
            disabled={busy}
            accept="image/png,image/jpeg,image/gif,image/webp"
            onChange={(event) => {
              const file = event.target.files?.[0]
              event.target.value = '' // so that the same file can be chosen again
              if (file) void run(async () => put({ image: await toPng(file) }))
            }}
          />
        </label>
      )}
      {logo && (
        <Button
          variant="link"
          isDisabled={busy}
          onPress={() =>
            run(async () => {
              await api.DELETE(path, { params })
              await onChange()
            })
          }
        >
          <Trash2 aria-hidden="true" />
          {t('logoRemove')}
        </Button>
      )}
    </div>
  )
}
