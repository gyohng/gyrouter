import { reactive } from 'vue'
import { api } from '@/api/http'
import { loadConfig } from '@/stores/config'
import { rereadOf } from '@/stores/quota'

// What a person takes to a browser to sign a credential in.
export type Device = {
  code: string
  url: string // where to type the code
  link?: string // the same page with the code filled in
  expires: number // unix ms
}

// The sign-in this page began: the code to show, and once it is over, how it went.
export const signing = reactive({
  credential: '',
  device: null as Device | null,
  isOver: false,
  failure: '',
})

export async function beginSignIn(credential: string) {
  Object.assign(signing, { credential, device: null, isOver: false, failure: '' })
  signing.device = await api<Device>(`/credentials/${credential}/signin`, {})
}

// signInEnded hears how a sign-in ended, this page's or another's. One that went well
// changed the config.
export function signInEnded({ credential, error }: { credential: string; error: string }) {
  if (!error) void loadConfig()

  if (credential !== signing.credential) return

  Object.assign(signing, { isOver: true, failure: error })
  if (!error) rereadOf(credential)
}
