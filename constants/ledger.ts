import { SelectOption } from "@/components/ledger/DropdownField";
import { Institution } from "@/types/ledger";

export const ROLE_OPTIONS: SelectOption[] = [
  { label: "Admin", value: "admin" },
  { label: "Payer", value: "payer" },
  { label: "Bursar", value: "bursar" },
];

export const INSTITUTIONS: Institution[] = [
  {
    id: "00000000-0000-4000-8000-000000000001",
    name: "JEWELS CHRISTIAN BAPTIST SCHOOL INC",
    campus: "7114, Poblacion East, Salug, Zamboanga del Norte",
  },
];

export const INSTITUTION_OPTIONS: SelectOption[] = INSTITUTIONS.map((institution) => ({
  label: institution.name,
  value: institution.id,
}));

export const PROGRAM_OPTIONS: SelectOption[] = [
  { label: "All Levels", value: "All Levels" },
  { label: "Nursery", value: "Nursery" },
  { label: "Kinder 1", value: "Kinder 1" },
  { label: "Kinder 2", value: "Kinder 2" },
  { label: "Grade 1", value: "Grade 1" },
  { label: "Grade 2", value: "Grade 2" },
  { label: "Grade 3", value: "Grade 3" },
  { label: "Grade 4", value: "Grade 4" },
  { label: "Grade 5", value: "Grade 5" },
  { label: "Grade 6", value: "Grade 6" },
];

export const YEAR_LEVEL_OPTIONS: SelectOption[] = [
  { label: "N/A", value: "N/A" },
  { label: "3-4 years old", value: "3-4 years old" },
  { label: "4-5 years old", value: "4-5 years old" },
  { label: "5-6 years old", value: "5-6 years old" },
  { label: "Kinder to Grade 6", value: "Kinder to Grade 6" },
];

export const FEE_CATEGORY_OPTIONS: SelectOption[] = [
  { label: "Registration Fee", value: "registration" },
  { label: "Monthly Fee", value: "monthly" },
  { label: "Project Fee", value: "project" },
];

export const FEE_NAME_OPTIONS: SelectOption[] = [
  { label: "Enrollment Registration Fee", value: "Enrollment Registration Fee" },
  { label: "Monthly School Fee", value: "Monthly School Fee" },
  { label: "Summer Tutorial Fee", value: "Summer Tutorial Fee" },
  { label: "Reading Comprehension & Writing", value: "Reading Comprehension & Writing" },
  { label: "Numeracy Skills", value: "Numeracy Skills" },
  { label: "Mathematics", value: "Mathematics" },
  { label: "Project Fee", value: "Project Fee" },
];

export const PROJECT_OPTIONS: SelectOption[] = [
  { label: "Academic Year 2025-2026 Enrollment", value: "Academic Year 2025-2026 Enrollment" },
  { label: "Summer Tutorial 2025", value: "Summer Tutorial 2025" },
  { label: "Reading Comprehension & Writing", value: "Reading Comprehension & Writing" },
  { label: "Numeracy Skills", value: "Numeracy Skills" },
  { label: "Mathematics", value: "Mathematics" },
  { label: "General School Ledger", value: "General School Ledger" },
];

export const DAY_OPTIONS: SelectOption[] = Array.from({ length: 28 }, (_, index) => {
  const day = String(index + 1);
  return { label: `Day ${day}`, value: day };
});

export const MONTH_OPTIONS: SelectOption[] = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
].map((month, index) => ({ label: month, value: String(index + 1) }));

export const RECORD_STATUS_OPTIONS: SelectOption[] = [
  { label: "Active", value: "active" },
  { label: "Inactive", value: "inactive" },
];

export const PAYMENT_STATUS_OPTIONS: SelectOption[] = [
  { label: "Pending", value: "pending" },
  { label: "Posted", value: "posted" },
  { label: "Void", value: "void" },
];

export const PAYMENT_METHOD_OPTIONS: SelectOption[] = [
  { label: "Cash", value: "cash" },
  { label: "Xendit", value: "xendit" },
  { label: "PayMongo (legacy)", value: "paymongo" },
];

export const TUTORIAL_COURSES = ["Reading Comprehension & Writing", "Numeracy Skills", "Mathematics"];

export const ENROLLMENT_AGE_REQUIREMENTS = ["Nursery: 3-4 years old", "Kinder 1: 4-5 years old", "Kinder 2: 5-6 years old"];
