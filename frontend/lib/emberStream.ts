export async function emberStream(body: unknown, signal: AbortSignal, delta: (text: string) => void) {
  const response = await fetch('/api/v1/tenant/ai/chat', {method:'POST',credentials:'include',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),signal})
  if (!response.ok) { const e=await response.json().catch(()=>({})); throw new Error(e.error?.message || 'Chưa kết nối được Ember.') }
  if (!response.headers.get('content-type')?.includes('text/event-stream')) return (await response.json()).data
  const reader=response.body!.getReader(); const decoder=new TextDecoder(); let buffer=''; let result:any
  try {
    for (;;) {
      const {done,value}=await reader.read(); buffer+=decoder.decode(value,{stream:!done})
      let end: number
      while((end=buffer.indexOf('\n\n'))>=0) {
        const packet=buffer.slice(0,end); buffer=buffer.slice(end+2)
        const event=packet.match(/^event: (.+)$/m)?.[1]; const raw=packet.split('\n').filter(l=>l.startsWith('data:')).map(l=>l.slice(5).trimStart()).join('\n')
        if(!raw)continue; const data=JSON.parse(raw)
        if(event==='delta')delta(data.text || data.content || '')
        if(event==='error')throw new Error(data.message || data.error || 'Ember chưa trả lời được.')
        if(event==='done')result=data
      }
      if(done)break
    }
    if(!result)throw new Error('Kết nối bị ngắt. Bạn gửi lại câu hỏi nhé.')
    return result
  } finally { reader.releaseLock() }
}
