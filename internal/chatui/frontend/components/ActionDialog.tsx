import { useCallback, useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";

type Request = {title:string; description:string; confirm:string; initial?:string};

export function useActionDialog(scope:string) {
  const [request,setRequest] = useState<Request>();
  const [value,setValue] = useState("");
  const resolve = useRef<((answer:string|null)=>void) | null>(null);
  const finish = useCallback((answer:string|null)=>{
    const done = resolve.current;
    resolve.current=null;
    setRequest(undefined);
    setValue("");
    done?.(answer);
  },[]);
  useEffect(()=>()=>finish(null),[scope,finish]);
  const ask=useCallback((next:Request)=>new Promise<string|null>((done)=>{
    if(resolve.current){done(null);return;}
    resolve.current=done;
    setRequest(next);
    setValue(next.initial??"");
  }),[]);
  const dialog=request&&(
    <Dialog open onOpenChange={(open)=>{if(!open) finish(null)}}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{request.title}</DialogTitle>
          <DialogDescription>{request.description}</DialogDescription>
        </DialogHeader>
        {request.initial!==undefined&&<textarea aria-label="分支消息" autoFocus rows={6} className="w-full rounded-md border p-3" value={value} onChange={e=>setValue(e.target.value)} />}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={()=>finish(null)}>取消</Button>
          <Button type="button" onClick={()=>finish(value)}>{request.confirm}</Button>
        </div>
      </DialogContent>
    </Dialog>
  );
  return {ask,dialog};
}
