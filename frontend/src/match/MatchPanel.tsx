import { useEffect, useRef, useState } from 'react'
import { logout } from '../auth/logout'
import { CallVideos } from '../call/CallVideos'
import { createMediaCall, isMediaMessage, type CallMedia, type MediaCall, type MediaSignal } from '../call/mediaCall'
import { OwnProfile } from '../profile/OwnProfile'

type MatchPair = {
  phase: 'matched' | 'ending'
  matchId: string
  peerUserId: string
  initiator: boolean
  error?: string
}

type MatchState =
  | { phase: 'idle'; notice?: string; error?: string }
  | { phase: 'connecting' | 'starting' }
  | { phase: 'waiting' | 'cancelling'; ticketId: string }
  | MatchPair

type MatchConnection = {
  socket: WebSocket
  state: MatchState
  timeout?: number
  call?: MediaCall
}

const responseTimeoutMs = 10_000
const retryMessage = '连接或匹配请求失败，请重试。'

const buttonText = {
  idle: '开始匹配',
  connecting: '连接中…',
  starting: '正在匹配…',
  waiting: '取消匹配',
  cancelling: '取消中…',
  matched: '挂断',
  ending: '挂断中…',
}

type MatchRequest =
  | { type: 'auth'; access_token: string }
  | { type: 'match_start' }
  | { type: 'match_cancel'; ticket_id: string }
  | { type: 'match_end'; match_id: string }
  | MediaSignal

function closeConnection(connection: MatchConnection) {
  window.clearTimeout(connection.timeout)
  connection.call?.close()
  connection.call = undefined
  const { socket } = connection
  socket.onopen = null
  socket.onmessage = null
  socket.onerror = null
  socket.onclose = null
  socket.close()
}

function readMessage(data: unknown): Record<string, unknown> | undefined {
  if (typeof data !== 'string') return

  try {
    const message: unknown = JSON.parse(data)
    if (typeof message === 'object' && message !== null && !Array.isArray(message)) {
      return message as Record<string, unknown>
    }
  } catch {
    return undefined
  }
}

export function MatchPanel({ accessToken, userId, onReturnToLogin }: {
  accessToken: string
  userId: string | null
  onReturnToLogin: (message?: string) => void
}) {
  const [match, setMatch] = useState<MatchState>({ phase: 'idle' })
  const [media, setMedia] = useState<CallMedia | null>(null)
  const active = useRef<MatchConnection | null>(null)
  const [logoutStatus, setLogoutStatus] = useState<'idle' | 'pending' | 'failed'>('idle')
  const logoutRequest = useRef<AbortController | null>(null)

  useEffect(() => () => {
    const request = logoutRequest.current
    logoutRequest.current = null
    request?.abort()

    const connection = active.current
    active.current = null
    if (connection) closeConnection(connection)
  }, [])

  async function handleLogout() {
    if (logoutRequest.current) return

    const request = new AbortController()
    logoutRequest.current = request
    setLogoutStatus('pending')
    const sessionEnded = await logout(accessToken, request)
    if (logoutRequest.current !== request) return

    if (sessionEnded) {
      onReturnToLogin()
    } else {
      logoutRequest.current = null
      setLogoutStatus('failed')
    }
  }

  function update(connection: MatchConnection, state: MatchState) {
    connection.state = state
    setMatch(state)
  }

  function release(connection: MatchConnection) {
    active.current = null
    closeConnection(connection)
    setMedia(null)
  }

  function fail(connection: MatchConnection) {
    if (active.current !== connection) return
    const state = connection.state
    release(connection)
    const error = state.phase === 'ending' && state.error ? state.error : retryMessage
    setMatch({ phase: 'idle', error })
  }

  function expectResponse(connection: MatchConnection) {
    window.clearTimeout(connection.timeout)
    connection.timeout = window.setTimeout(() => fail(connection), responseTimeoutMs)
  }

  function send(connection: MatchConnection, message: MatchRequest) {
    try {
      if (connection.socket.readyState !== WebSocket.OPEN) {
        fail(connection)
        return
      }
      connection.socket.send(JSON.stringify(message))
    } catch {
      fail(connection)
    }
  }

  function sendMatchStart(connection: MatchConnection) {
    update(connection, { phase: 'starting' })
    expectResponse(connection)
    send(connection, { type: 'match_start' })
  }

  function sendMatchCancel(connection: MatchConnection, ticketId: string) {
    update(connection, { phase: 'cancelling', ticketId })
    expectResponse(connection)
    send(connection, { type: 'match_cancel', ticket_id: ticketId })
  }

  function stopMedia(connection: MatchConnection) {
    connection.call?.close()
    connection.call = undefined
    setMedia(null)
  }

  function sendMatchEnd(connection: MatchConnection, state: MatchPair, error?: string) {
    stopMedia(connection)
    update(connection, { ...state, phase: 'ending', error })
    expectResponse(connection)
    send(connection, { type: 'match_end', match_id: state.matchId })
  }

  function startMedia(connection: MatchConnection, pair: MatchPair) {
    function isCurrent() {
      const state = connection.state
      return active.current === connection && connection.call === call &&
        state.phase === 'matched' && state.matchId === pair.matchId
    }

    const call: MediaCall = createMediaCall({
      matchId: pair.matchId,
      initiator: pair.initiator,
      onSignal: (signal) => { if (isCurrent()) send(connection, signal) },
      onMedia: (view) => { if (isCurrent()) setMedia(view) },
      onFailure: (error) => { if (isCurrent()) sendMatchEnd(connection, pair, error) },
    })
    // Bind the call before requesting devices so the socket can receive early signals.
    connection.call = call
    void call.start()
  }

  function handleMessage(connection: MatchConnection, data: unknown) {
    if (active.current !== connection) return

    const message = readMessage(data)
    const state = connection.state
    if (state.phase === 'connecting') {
      if (message?.type === 'auth_error') {
        release(connection)
        onReturnToLogin('认证失败，请重新登录。')
      } else if (message?.type === 'auth_ok') {
        sendMatchStart(connection)
      } else {
        fail(connection)
      }
      return
    }

    if (message && isMediaMessage(message.type)) {
      if (state.phase === 'matched' && message.match_id === state.matchId) connection.call?.receive(message)
      return
    }

    if (message?.type === 'match_cancelled' || message?.type === 'match_cancel_rejected') {
      if (state.phase !== 'cancelling' || message.ticket_id !== state.ticketId) return

      if (message.type === 'match_cancelled') {
        window.clearTimeout(connection.timeout)
        update(connection, { phase: 'idle' })
      } else {
        fail(connection)
      }
      return
    }

    if (message?.type === 'match_ended' || message?.type === 'match_end_rejected') {
      if ((state.phase !== 'matched' && state.phase !== 'ending') || message.match_id !== state.matchId) return

      if (message.type === 'match_end_rejected') {
        if (state.phase === 'ending') fail(connection)
        return
      }

      window.clearTimeout(connection.timeout)
      stopMedia(connection)
      const notice = message.reason === 'peer_disconnected'
        ? '对方已断开，可以重新匹配。'
        : '匹配已结束，可以重新匹配。'
      update(connection, state.error ? { phase: 'idle', error: state.error } : { phase: 'idle', notice })
      return
    }

    if (state.phase === 'starting' || state.phase === 'waiting' || state.phase === 'cancelling') {
      if (message?.type === 'match_found' &&
          typeof message.match_id === 'string' && message.match_id !== '' &&
          typeof message.peer_user_id === 'string' && message.peer_user_id !== '' &&
          typeof message.initiator === 'boolean') {
        window.clearTimeout(connection.timeout)
        const pair: MatchPair = {
          phase: 'matched',
          matchId: message.match_id,
          peerUserId: message.peer_user_id,
          initiator: message.initiator,
        }
        update(connection, pair)
        startMedia(connection, pair)
      } else if (state.phase === 'starting') {
        if (message?.type === 'match_waiting' &&
            typeof message.ticket_id === 'string' && message.ticket_id !== '') {
          window.clearTimeout(connection.timeout)
          update(connection, { phase: 'waiting', ticketId: message.ticket_id })
        } else {
          fail(connection)
        }
      }
    }
  }

  function handleMatchAction() {
    if (logoutRequest.current) return

    const current = active.current
    if (current) {
      const state = current.state
      if (state.phase === 'idle') {
        sendMatchStart(current)
      } else if (state.phase === 'waiting') {
        sendMatchCancel(current, state.ticketId)
      } else if (state.phase === 'matched') {
        sendMatchEnd(current, state)
      }
      return
    }

    let socket: WebSocket
    try {
      const url = new URL('/ws', window.location.href)
      url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
      socket = new WebSocket(url)
    } catch {
      setMatch({ phase: 'idle', error: retryMessage })
      return
    }

    const connection: MatchConnection = { socket, state: { phase: 'connecting' } }
    active.current = connection
    setMatch(connection.state)
    expectResponse(connection)

    socket.onopen = () => {
      if (active.current === connection) send(connection, { type: 'auth', access_token: accessToken })
    }
    socket.onmessage = (event) => handleMessage(connection, event.data)
    socket.onerror = () => fail(connection)
    socket.onclose = () => fail(connection)
  }

  const canUseMatchAction = match.phase === 'idle' || match.phase === 'waiting' || match.phase === 'matched'

  return (
    <>
      <header className="signed-in-header">
        <OwnProfile userId={userId} />
        <div className="account-actions">
          <button type="button" onClick={handleLogout} disabled={logoutStatus === 'pending'}>
            {logoutStatus === 'pending' ? '登出中…' : '登出'}
          </button>
          {logoutStatus === 'failed' && <p className="error" role="alert">暂时无法登出，请稍后重试。</p>}
        </div>
      </header>
      <section className={media ? 'panel call-panel' : 'panel'} aria-labelledby="match-title">
        <h1 id="match-title">随机匹配</h1>
        {media && <CallVideos media={media} />}
        <button
          type="button"
          disabled={logoutStatus === 'pending' || !canUseMatchAction}
          onClick={handleMatchAction}
        >
          {buttonText[match.phase]}
        </button>
        {match.phase === 'waiting' && <p className="match-status" role="status">正在等待其他用户…</p>}
        {match.phase === 'ending' && match.error && <p className="error" role="alert">{match.error}</p>}
        {match.phase === 'idle' && match.notice && <p className="match-status" role="status">{match.notice}</p>}
        {match.phase === 'idle' && match.error && <p className="error" role="alert">{match.error}</p>}
      </section>
    </>
  )
}
