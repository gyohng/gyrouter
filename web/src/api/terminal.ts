// shell opens the terminal of a credential: bytes both ways, and the size of the window as
// a line of JSON.
export function shell(credential: string) {
  const socket = new WebSocket(`/api/credentials/${credential}/terminal`)
  socket.binaryType = 'arraybuffer'

  return socket
}
