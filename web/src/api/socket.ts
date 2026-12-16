// The tab's WebSocket connection, bound to the REST client's token handling.

import { clientEvents, getAccessToken, refreshSession } from './http'
import { RealtimeSocket } from './ws'

export const socket = new RealtimeSocket({
  getToken: getAccessToken,
  refreshToken: async () => (await refreshSession()).access_token,
  onSessionEnded: (code) => clientEvents.emit('ended', { code }),
})

// Keep the live connection's token current after HTTP refreshes.
clientEvents.on('token', ({ token }) => socket.updateToken(token))
