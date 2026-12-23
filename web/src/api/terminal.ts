// shell opens the terminal of a credential: bytes both ways, the size of the window as a line
// of JSON, and one back that tells whether the CLI is installed.
export function shell(credential: string) {
  const socket = new WebSocket(`/api/credentials/${credential}/terminal`)
  socket.binaryType = 'arraybuffer'

  return socket
}
