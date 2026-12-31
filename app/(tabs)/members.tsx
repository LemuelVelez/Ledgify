import { CrudScreen, type FieldConfig } from "@/components/ledger/CrudScreen";
import { ScreenShell } from "@/components/ledger/ScreenShell";
import { PROGRAM_OPTIONS, RECORD_STATUS_OPTIONS, ROLE_OPTIONS, YEAR_LEVEL_OPTIONS } from "@/constants/ledger";
import { allows } from "@/constants/permissions";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import type { User } from "@/types/ledger";
import { getLabel } from "@/utils/ledger";
type MemberForm=User&{temporaryPassword?:string};
export default function MembersScreen(){
  const {currentUser,users,createUser,updateUser,deleteUser,syncNow}=useLedger();const canWrite=allows(currentUser.role,"members.write");
  const fields:FieldConfig<MemberForm>[]=[{key:"role",label:"Role",type:"dropdown",options:ROLE_OPTIONS,required:true},{key:"name",label:"Full name",type:"text",required:true},{key:"email",label:"Email",type:"text",required:true},{key:"phone",label:"Phone (E.164)",type:"text"},{key:"smsOptIn",label:"SMS reminders",type:"boolean"},{key:"program",label:"Grade level",type:"dropdown",options:PROGRAM_OPTIONS,required:true},{key:"yearLevel",label:"Age group",type:"dropdown",options:YEAR_LEVEL_OPTIONS,required:true},{key:"status",label:"Status",type:"dropdown",options:RECORD_STATUS_OPTIONS,required:true},{key:"temporaryPassword",label:"Temporary password (12+ characters)",type:"password",required:true,createOnly:true}];
  const makeInitial=():MemberForm=>({id:"",institutionId:currentUser.institutionId,name:"",email:"",role:"payer",program:"All Levels",yearLevel:"N/A",status:"active",phone:"",smsOptIn:false,mustChangePassword:true,version:0,updatedAt:"",deletedAt:null,temporaryPassword:""});
  return <ScreenShell title="Members" subtitle="Authorized school account records" currentRole={currentUser.role}><CrudScreen<MemberForm> addLabel="Add member" emptyText="No synchronized member records." readOnlyText="Member changes require administrator access." records={users} fields={fields} makeInitial={makeInitial} onCreate={u=>createUser(u,u.temporaryPassword)} onUpdate={updateUser} onDelete={deleteUser} canCreate={canWrite} canUpdate={canWrite} canDelete={canWrite} canEditRecord={u=>u.id!==currentUser.id} canDeleteRecord={u=>u.id!==currentUser.id&&u.status==="active"} onRefresh={syncNow} renderTitle={u=>u.name} renderSubtitle={u=>`${getLabel(ROLE_OPTIONS,u.role)} • ${u.program}`} renderMeta={u=>`${u.email} • ${u.status}`}/></ScreenShell>;
}
