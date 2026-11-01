export function useEmberDock(){
 const open=useState('ember-open',()=>false)
 const campaign=useState('ember-campaign',()=>"")
 function openChat(id?:string){if(typeof id==='string')campaign.value=id;open.value=true}
 return {openChat}
}
