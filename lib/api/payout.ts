export type Beneficiary="platform"|"school";
export type Channel="sms"|"email";
export type Challenge={challengeId:string;channel:Channel;maskedDestination:string;expiresAt:string;resendAt:string;availableChannels:Channel[]};
export type Account={id:string;beneficiary:Beneficiary;type:"bank"|"ewallet";institutionName:string;bic:string;accountName:string;lastFour:string;status:"active"|"pending";version:number;updatedAt:string};
export type Summary={balances:{beneficiary:Beneficiary;availableCentavos:number;canWithdraw:boolean}[];transferFeeCentavos:number;enabled:boolean;disabledReason?:string};
export type Payout={id:string;beneficiary:Beneficiary;clientOpId:string;referenceNumber:string;provider:string;amountCentavos:number;transferFeeCentavos:number;receiveCentavos:number;status:"pending"|"succeeded"|"failed";failureCode?:string;createdAt:string;lastFour:string;institutionName:string};
export type Prepared=Challenge&{amountCentavos:number;transferFeeCentavos:number;receiveCentavos:number;provider:string;account:Account;clientOpId:string};
export type InstitutionCodes=Record<"instapay"|"pesonet",{provider_code?:string}[]>;
