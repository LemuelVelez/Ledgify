import { ApiClient, ApiError } from "@/lib/api/client";
import { bindUser, readState, takeBatch, applyResults, applyPull, restartPull, saveDashboard } from "./repository";
import type { Dashboard } from "@/types/ledger";
import type { PullResponse, Result } from "./types";
import { manilaPeriod } from "@/utils/ledger";

export class SyncEngine {
  private running: Promise<void> | null = null;
  private failures=0;
  private retryAfter=0;
  private stopped=false;
  constructor(private readonly api:ApiClient,private readonly changed:()=>Promise<void>,private readonly status:(s:"syncing"|"online"|"error",message?:string)=>void){}
  resume(){this.stopped=false;this.failures=0;this.retryAfter=0;}
  async stop(){this.stopped=true;await this.running?.catch(()=>undefined);}
  run(force=false):Promise<void>{
    if(this.running)return this.running;
    if(this.stopped||(!force&&Date.now()<this.retryAfter))return Promise.resolve();
    const task=this.sync();this.running=task;
    void task.finally(()=>{if(this.running===task)this.running=null;}).catch(()=>undefined);
    return task;
  }
  private async sync(){
    if(!this.api.current)return;
    this.status("syncing");
    try{
      const session=await this.api.validate();const user=session.user;
      await bindUser(user);await this.changed();
      if(user.mustChangePassword||this.stopped){this.status("online");return;}
      for(let batchNumber=0;batchNumber<20&&!this.stopped;batchNumber++){
        const operations=await takeBatch(user);if(!operations.length)break;
        const response=await this.api.call<{results:Result[]}>("/sync/push","POST",{operations});
        await applyResults(user,operations,response.results);await this.changed();
      }
      let reset=false;
      for(let page=0;page<100&&!this.stopped;page++){
        const {cursor}=await readState();let result:PullResponse;
        try{result=await this.api.call<PullResponse>(`/sync/pull?cursor=${encodeURIComponent(cursor)}&limit=200`);}
        catch(e){if(!reset&&e instanceof ApiError&&e.code==="invalid_cursor"){reset=true;await restartPull(user);continue;}throw e;}
        await applyPull(user,cursor,result);await this.changed();if(!result.hasMore)break;
      }
      if(!this.stopped){const p=manilaPeriod();const dashboard=await this.api.call<Dashboard>(`/dashboard?periodYear=${p.periodYear}&periodMonth=${p.periodMonth}`);await saveDashboard(user,dashboard);await this.changed();}
      this.failures=0;this.retryAfter=0;this.status("online");
    }catch(e){this.failures++;this.retryAfter=Date.now()+Math.min(300000,2000*2**Math.min(this.failures,7));this.status("error",e instanceof Error?e.message:"Synchronization failed.");await this.changed();throw e;}
  }
}
