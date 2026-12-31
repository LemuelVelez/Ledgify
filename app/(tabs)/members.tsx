import { CrudScreen, FieldConfig } from "@/components/ledger/CrudScreen";
import { RoleAccessNotice } from "@/components/ledger/RoleAccessNotice";
import { ScreenShell } from "@/components/ledger/ScreenShell";
import { PROGRAM_OPTIONS, RECORD_STATUS_OPTIONS, ROLE_OPTIONS, YEAR_LEVEL_OPTIONS } from "@/constants/ledger";
import { allows } from "@/constants/permissions";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import { User } from "@/types/ledger";
import { getLabel } from "@/utils/ledger";

export default function MembersScreen() {
  const { currentUser, users, createUser, updateUser, deleteUser } = useLedger();
  const canViewMembers = allows(currentUser.role, "members.read");

  const fields: FieldConfig<User>[] = [
    { key: "role", label: "Role", type: "dropdown", options: ROLE_OPTIONS, required: true },
    { key: "name", label: "Full name", type: "text", required: true },
    { key: "email", label: "Email", type: "text", required: true },
    { key: "program", label: "Grade level", type: "dropdown", options: PROGRAM_OPTIONS, required: true },
    { key: "yearLevel", label: "Age group", type: "dropdown", options: YEAR_LEVEL_OPTIONS, required: true },
    { key: "status", label: "Status", type: "dropdown", options: RECORD_STATUS_OPTIONS, required: true },
  ];

  const makeInitialUser = (): User => ({
    id: "",
    name: "",
    email: "",
    role: "payer",
    program: "All Levels",
    yearLevel: "N/A",
    status: "active",
  });

  return (
    <ScreenShell title="Members" subtitle="Admin, bursar, and payer records" currentRole={currentUser.role}>
      {canViewMembers ? (
        <CrudScreen
          addLabel="Add member"
          emptyText="No member records yet."
          readOnlyText="Ledger records are not connected to the server in this phase. No local financial changes are permitted."
          fields={fields}
          records={users.filter((user) => currentUser.role === "admin" || (currentUser.role === "bursar" ? user.role === "payer" : user.id === currentUser.id))}
          makeInitial={makeInitialUser}
          onCreate={createUser}
          onUpdate={updateUser}
          onDelete={deleteUser}
          canCreate={false}
          canUpdate={false}
          canDelete={false}
          renderTitle={(user) => user.name || "New member"}
          renderSubtitle={(user) => `${getLabel(ROLE_OPTIONS, user.role)} • ${user.program}`}
          renderMeta={(user) => `${user.email} • ${getLabel(RECORD_STATUS_OPTIONS, user.status)}`}
        />
      ) : (
        <RoleAccessNotice
          title="Members are not available for this account"
          description="Sign in with an administrator account to manage member records."
          icon="lock-closed-outline"
        />
      )}
    </ScreenShell>
  );
}
