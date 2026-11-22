export type MediaSignal =
  | { type: 'webrtc_offer' | 'webrtc_answer'; match_id: string; sdp: string }
  | { type: 'webrtc_ice_candidate'; match_id: string; candidate: RTCIceCandidateInit }

export type CallMedia = {
  phase: 'requesting' | 'connecting' | 'connected'
  local: MediaStream | null
  remote: MediaStream | null
}

const setupTimeoutMs = 30_000
const disconnectTimeoutMs = 5_000
const maxQueuedSignals = 256
const connectionError = '音视频连接失败，请重新匹配。'

export function isMediaMessage(type: unknown): boolean {
  return typeof type === 'string' && /^webrtc_(offer|answer|ice_candidate)(_rejected)?$/.test(type)
}

function isIceCandidate(value: unknown): value is RTCIceCandidateInit {
  if (typeof value !== 'object' || value === null) return false
  const { candidate, sdpMid, sdpMLineIndex, usernameFragment } = value as Record<string, unknown>
  return typeof candidate === 'string' &&
    (sdpMid == null || typeof sdpMid === 'string') &&
    (sdpMLineIndex == null || typeof sdpMLineIndex === 'number') &&
    (usernameFragment == null || typeof usernameFragment === 'string')
}

export function createMediaCall({ matchId, initiator, onSignal, onMedia, onFailure }: {
  matchId: string
  initiator: boolean
  onSignal: (signal: MediaSignal) => void
  onMedia: (media: CallMedia) => void
  onFailure: (error: string) => void
}) {
  let peer: RTCPeerConnection | undefined
  let local: MediaStream | null = null
  let remote: MediaStream | null = null
  let phase: CallMedia['phase'] = 'requesting'
  let closed = false
  let ready = false
  let processing = false
  let setupTimeout: number | undefined
  let disconnectTimeout: number | undefined
  const pendingSignals: Record<string, unknown>[] = []
  const pendingIce: RTCIceCandidateInit[] = []

  function showMedia(nextPhase = phase) {
    phase = nextPhase
    if (!closed) onMedia({ phase, local, remote })
  }

  function close() {
    if (closed) return
    closed = true
    window.clearTimeout(setupTimeout)
    window.clearTimeout(disconnectTimeout)
    pendingSignals.length = 0
    pendingIce.length = 0

    if (peer) {
      peer.onicecandidate = null
      peer.ontrack = null
      peer.onconnectionstatechange = null
      peer.close()
      peer = undefined
    }
    for (const track of local?.getTracks() ?? []) {
      track.onended = null
      track.stop()
    }
    remote?.getTracks().forEach((track) => track.stop())
    local = null
    remote = null
  }

  function fail(error = connectionError) {
    if (closed) return
    close()
    onFailure(error)
  }

  async function sendDescription(connection: RTCPeerConnection, description: RTCSessionDescriptionInit) {
    if (closed) return
    await connection.setLocalDescription(description)
    if (closed) return
    const localDescription = connection.localDescription
    if (!localDescription?.sdp || (localDescription.type !== 'offer' && localDescription.type !== 'answer')) {
      throw new Error('Missing local description')
    }
    onSignal({
      type: localDescription.type === 'offer' ? 'webrtc_offer' : 'webrtc_answer',
      match_id: matchId,
      sdp: localDescription.sdp,
    })
  }

  async function applySignal(connection: RTCPeerConnection, signal: Record<string, unknown>) {
    if (signal.type === 'webrtc_ice_candidate') {
      const candidate = signal.candidate
      if (!isIceCandidate(candidate)) throw new Error('Invalid ICE candidate')
      if (!connection.remoteDescription) {
        if (pendingIce.length >= maxQueuedSignals) throw new Error('Too many ICE candidates')
        pendingIce.push(candidate)
      } else {
        await connection.addIceCandidate(candidate)
      }
      return
    }

    const expectedType = initiator ? 'webrtc_answer' : 'webrtc_offer'
    if (signal.type !== expectedType || typeof signal.sdp !== 'string' ||
        !signal.sdp || connection.remoteDescription) {
      throw new Error('Unexpected remote description')
    }

    await connection.setRemoteDescription({ type: initiator ? 'answer' : 'offer', sdp: signal.sdp })
    // Unlike other signaling, remote ICE can legally arrive before the SDP.
    for (const candidate of pendingIce.splice(0)) {
      if (closed) return
      await connection.addIceCandidate(candidate)
    }
    if (!initiator && !closed) await sendDescription(connection, await connection.createAnswer())
  }

  async function processSignals() {
    const connection = peer
    if (!ready || processing || !connection) return

    processing = true
    try {
      while (!closed) {
        const signal = pendingSignals.shift()
        if (!signal) break
        await applySignal(connection, signal)
      }
    } catch {
      fail()
    } finally {
      processing = false
    }
  }

  function receive(signal: Record<string, unknown>) {
    if (closed) return
    if (typeof signal.type === 'string' && signal.type.endsWith('_rejected')) {
      fail()
      return
    }
    if (pendingSignals.length >= maxQueuedSignals) {
      fail()
      return
    }
    pendingSignals.push(signal)
    void processSignals()
  }

  async function start() {
    showMedia()
    setupTimeout = window.setTimeout(() => {
      fail(phase === 'requesting' ? '摄像头和麦克风未就绪，请重新匹配。' : connectionError)
    }, setupTimeoutMs)

    try {
      const connection = new RTCPeerConnection()
      peer = connection
      connection.onicecandidate = ({ candidate }) => {
        if (!closed) onSignal({
          type: 'webrtc_ice_candidate',
          match_id: matchId,
          candidate: candidate?.toJSON() ?? { candidate: '' },
        })
      }
      connection.ontrack = ({ track }) => {
        if (closed) return
        remote ??= new MediaStream()
        remote.addTrack(track)
        showMedia()
      }
      connection.onconnectionstatechange = () => {
        if (closed) return
        window.clearTimeout(disconnectTimeout)
        switch (connection.connectionState) {
          case 'connected':
            window.clearTimeout(setupTimeout)
            showMedia('connected')
            break
          case 'disconnected':
            showMedia('connecting')
            disconnectTimeout = window.setTimeout(() => fail(), disconnectTimeoutMs)
            break
          case 'failed':
          case 'closed':
            fail()
        }
      }

      const stream = await navigator.mediaDevices.getUserMedia({ audio: true, video: true })
      if (closed) {
        stream.getTracks().forEach((track) => track.stop())
        return
      }

      local = stream
      showMedia('connecting')
      for (const track of stream.getTracks()) {
        track.onended = () => fail('摄像头或麦克风已断开，请重新匹配。')
        connection.addTrack(track, stream)
      }
      if (initiator) await sendDescription(connection, await connection.createOffer())
      if (closed) return
      ready = true
      void processSignals()
    } catch {
      fail(phase === 'requesting' ? '无法使用摄像头或麦克风，请检查权限后重新匹配。' : connectionError)
    }
  }

  return { start, receive, close }
}

export type MediaCall = ReturnType<typeof createMediaCall>
