// Safari/iOS keeps a capture route after getUserMedia unless its session is explicitly restored.
// Always stop microphone tracks before media playback: setting playback while capturing can end those tracks.
type SessionNavigator = Navigator & {audioSession?: {type: 'auto'|'playback'|'play-and-record'}}
export function emberAudioSession(mode:'capture'|'recording'|'media') {
  if(typeof navigator==='undefined')return
  const session=(navigator as SessionNavigator).audioSession
  if(!session)return
  try {session.type=mode==='capture'?'auto':mode==='recording'?'play-and-record':'playback'}catch{/* Browsers without a writable audio session keep their normal media route. */}
}
