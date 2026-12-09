import { toast } from 'sonner'
import { errorText } from '@/i18n'

export function notifyError(error: unknown) {
  toast.error(errorText(error))
}

export function notifySuccess(message: string) {
  toast.success(message)
}

export function notifyInfo(message: string) {
  toast.info(message)
}
