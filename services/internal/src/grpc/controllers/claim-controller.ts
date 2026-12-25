import type { FileClaimReply, FileClaimRequest } from "@fm/shared/protobuf/generated/fminternal/internal_service";
import type { ClaimService } from "../../services/claim-service";
import type { GrpcCall, GrpcCallback } from "./types";
import { Controller, Method } from "../grpc-method-decorator";

@Controller("claimController")
export class ClaimGrpcController {
    private readonly claimService: ClaimService;

    constructor(claimService: ClaimService) {
        this.claimService = claimService;
    }

    @Method("fileClaim")
    async fileClaim(call: GrpcCall<FileClaimRequest>, callback: GrpcCallback<FileClaimReply>) {
        callback(null, await this.claimService.file(call.request));
    }
}
