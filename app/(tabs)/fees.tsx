import { CrudScreen, type FieldConfig } from "@/components/ledger/CrudScreen";
import { ScreenShell } from "@/components/ledger/ScreenShell";
import { DAY_OPTIONS, FEE_CATEGORY_OPTIONS, PROGRAM_OPTIONS, RECORD_STATUS_OPTIONS } from "@/constants/ledger";
import { allows } from "@/constants/permissions";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import type { Fee } from "@/types/ledger";
import { formatCurrency, getLabel } from "@/utils/ledger";
export default function FeesScreen(){
  const {activeInstitutionId,currentUser,fees,createFee,updateFee,deleteFee,syncNow}=useLedger();
  const canWrite=allows(currentUser.role,"fees.write");
  const fields:FieldConfig<Fee>[]=[{key:"category",label:"Fee category",type:"dropdown",options:FEE_CATEGORY_OPTIONS,required:true},{key:"name",label:"Fee name",type:"text",required:true},{key:"program",label:"Grade level",type:"dropdown",options:PROGRAM_OPTIONS,required:true},{key:"projectName",label:"Ledger group",type:"text",required:true},{key:"amountCentavos",label:"Amount (PHP)",type:"money",required:true},{key:"dueDay",label:"Due day",type:"dropdown",numeric:true,options:DAY_OPTIONS,required:true},{key:"status",label:"Status",type:"dropdown",options:RECORD_STATUS_OPTIONS,required:true}];
  const makeInitial=():Fee=>({id:"",institutionId:activeInstitutionId,category:"registration",name:"",program:"All Levels",projectName:"General School Ledger",amountCentavos:0,dueDay:1,status:"active",version:0,updatedAt:"",deletedAt:null});
  return <ScreenShell title="Fees" subtitle="Registration, monthly and project fees" currentRole={currentUser.role}><CrudScreen addLabel="Add fee" emptyText="No synchronized fees." readOnlyText="Fees are managed by the administrator." records={fees} fields={fields} makeInitial={makeInitial} onCreate={createFee} onUpdate={updateFee} onDelete={deleteFee} canCreate={canWrite} canUpdate={canWrite} canDelete={canWrite} canDeleteRecord={f=>f.status==="active"} onRefresh={syncNow} renderTitle={f=>f.name} renderSubtitle={f=>`${getLabel(FEE_CATEGORY_OPTIONS,f.category)} • ${f.program}`} renderMeta={f=>`${formatCurrency(f.amountCentavos)} • Due day ${f.dueDay} • ${f.status}`}/></ScreenShell>;
}
