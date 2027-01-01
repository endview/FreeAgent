import test from "node:test";
import assert from "node:assert/strict";
import {splitMentions,editTags} from "../frontend/lib/mention-parts.ts";
import {configureDrafts,saveMessageDraft,mentionTags,mentionQuote,saveMentionQuote} from "../frontend/lib/drafts.ts";

const tag=(name,start)=>({name,start,id:"member-"+name,revision:1,model:"echo"});

test("plain @ names and email addresses carry no identity",()=>{
 for(const text of ["@甲 看项目 @乙 查代码","a@b.com","引用：@甲","\u0060@甲\u0060"]){
  assert.deepEqual(splitMentions(text,[]).preview,[])
 }
});
test("mention preview groups adjacent tags and separates subsequent objectives",()=>{
 const text="背景 @甲 @乙 看性能 @丙 查成本"
 const plan=splitMentions(text,["甲","乙","丙"].map(n=>tag(n,text.indexOf("@"+n))))
 assert.equal(plan.background,"背景")
 assert.deepEqual(plan.preview.map(p=>p.text),["看性能","看性能","查成本"])
 assert.equal(plan.parts.map(p=>p.text).join(""),text)
});
test("editing a name drops its grant; prefix edits retain UTF-16 offsets",()=>{
 const before="@甲 查日志"
 assert.deepEqual(editTags([tag("甲",0)],before,"@乙 查日志",2),[])
 assert.deepEqual(editTags([tag("甲",0)],before,"𠮷 "+before,3),[tag("甲",3)])
});
test("mentions, quote and attachment opt-outs survive scoped draft restore",()=>{
 const db=new Map()
 const storage={getItem:k=>db.get(k),setItem:(k,v)=>db.set(k,v),removeItem:k=>db.delete(k)}
 configureDrafts("local",storage)
 const selected=[{...tag("甲",0),excludeFiles:true}]
 saveMessageDraft("c","@甲 查日志",selected)
 saveMentionQuote("c",{key:"15",name:"乙",raw:"约束"})
 configureDrafts("other",storage)
 assert.deepEqual(mentionTags("c"),[])
 assert.equal(mentionQuote("c"),undefined)
 configureDrafts("local",storage)
 assert.deepEqual(mentionTags("c"),selected)
 assert.equal(mentionQuote("c").key,"15")
});
