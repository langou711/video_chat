import { useEffect, useRef } from 'react'
import type { CallMedia } from './mediaCall'

const callStatus = {
  requesting: '正在请求摄像头和麦克风…',
  connecting: '正在连接音视频…',
  connected: '音视频已连接',
}

function CallVideo({ stream, local }: { stream: MediaStream | null; local: boolean }) {
  const video = useRef<HTMLVideoElement>(null)

  useEffect(() => {
    const element = video.current
    if (!element) return
    element.srcObject = stream
    return () => { element.srcObject = null }
  }, [stream])

  return (
    <figure>
      <video ref={video} autoPlay playsInline muted={local} controls={!local && stream !== null} />
      <figcaption>{local ? '我的画面' : '对方画面'}</figcaption>
    </figure>
  )
}

export function CallVideos({ media }: { media: CallMedia }) {
  return (
    <>
      <p className="match-status" role="status">{callStatus[media.phase]}</p>
      <div className="call-videos">
        <CallVideo stream={media.local} local />
        <CallVideo stream={media.remote} local={false} />
      </div>
    </>
  )
}
