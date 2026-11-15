import {
    LoginAccountReply_Status,
    SecondPasswordStatus,
} from "@fm/shared/protobuf/generated/fminternal/internal_service";
import type { AccountService } from "../../services/account-service";
import type { SessionService } from "../../services/session-service";
import type {
    LoginAccountReply,
    LoginAccountRequest,
    SetAccountRoleReply,
    SetAccountRoleRequest,
    SetAccountChatBlockedReply,
    SetAccountChatBlockedRequest,
    SetAccountBannedReply,
    SetAccountBannedRequest,
    SecondPasswordReply,
    SetSecondPasswordRequest,
    RemoveSecondPasswordRequest,
} from "@fm/shared/protobuf/generated/fminternal/internal_service";
import type { GrpcCall, GrpcCallback } from "./types";
import { Controller, Method } from "../grpc-method-decorator";

type LoginAccountCall = { request: LoginAccountRequest };
type InternalConfig = { grpc: { host: string; port: number } };

@Controller("authController")
export class AuthGrpcController {
    private readonly accountService: AccountService;
    private readonly sessionService: SessionService;
    private readonly internalConfig: InternalConfig;

    constructor(accountService: AccountService, sessionService: SessionService, internalConfig: InternalConfig) {
        this.accountService = accountService;
        this.sessionService = sessionService;
        this.internalConfig = internalConfig;
    }

    @Method("loginAccount")
    async loginAccount(call: LoginAccountCall, callback: GrpcCallback<LoginAccountReply>) {
        const result = await this.accountService.loginAccount(
            call.request.loginId,
            call.request.password,
            call.request.macAddress,
            call.request.ipAddress,
            call.request.initialRole,
        );
        if (
            result.status === LoginAccountReply_Status.SUCCESS ||
            result.status === LoginAccountReply_Status.REGISTERED
        ) {
            const accountId = result.accountId ?? 0;
            const begin = await this.sessionService.beginLogin(
                accountId,
                `${this.internalConfig.grpc.host}:${this.internalConfig.grpc.port}`,
            );
            if (!begin.ok) {
                callback(null, {
                    status: LoginAccountReply_Status.ALREADY_LOGGED_IN,
                    accountId: 0,
                    gender: 0,
                    isChatBlocked: false,
                    chatBlockedUntilUnixMs: 0,
                    role: result.role ?? 0,
                });
                return;
            }
        }
        const blockedUntil = result.chatBlockedUntil ? new Date(result.chatBlockedUntil).getTime() : 0;
        callback(null, {
            status: result.status,
            accountId: result.accountId ?? 0,
            gender: result.gender ?? 0,
            isChatBlocked: blockedUntil > Date.now(),
            chatBlockedUntilUnixMs: blockedUntil,
            role: result.role ?? 0,
        });
    }

    @Method("setAccountRole")
    async setAccountRole(call: GrpcCall<SetAccountRoleRequest>, callback: GrpcCallback<SetAccountRoleReply>) {
        const ok = await this.accountService.setAccountRole(call.request.accountId >>> 0, call.request.role >>> 0);
        callback(null, { ok });
    }

    @Method("setAccountChatBlocked")
    async setAccountChatBlocked(
        call: GrpcCall<SetAccountChatBlockedRequest>,
        callback: GrpcCallback<SetAccountChatBlockedReply>,
    ) {
        const result = await this.accountService.setChatBlockedByName(
            call.request.worldId >>> 0,
            call.request.characterName,
            call.request.days | 0,
        );
        callback(null, {
            ok: result.ok,
            characterId: result.characterId,
            chatBlockedUntilUnixMs: result.chatBlockedUntilUnixMs,
        });
    }

    @Method("setAccountBanned")
    async setAccountBanned(call: GrpcCall<SetAccountBannedRequest>, callback: GrpcCallback<SetAccountBannedReply>) {
        const ok = await this.accountService.setAccountBanned(call.request.accountId >>> 0, call.request.reason);
        callback(null, { ok });
    }

    @Method("setSecondPassword")
    async setSecondPassword(call: GrpcCall<SetSecondPasswordRequest>, callback: GrpcCallback<SecondPasswordReply>) {
        const result = await this.accountService.setSecondPassword(call.request.accountId >>> 0, call.request.password);
        let status = SecondPasswordStatus.SECOND_PASSWORD_INVALID;
        switch (result) {
            case "success":
                status = SecondPasswordStatus.SECOND_PASSWORD_SUCCESS;
                break;
            case "already_set":
                status = SecondPasswordStatus.SECOND_PASSWORD_ALREADY_SET;
                break;
            case "not_set":
                status = SecondPasswordStatus.SECOND_PASSWORD_NOT_SET;
                break;
            case "locked":
                status = SecondPasswordStatus.SECOND_PASSWORD_LOCKED;
                break;
        }
        callback(null, { status });
    }

    @Method("removeSecondPassword")
    async removeSecondPassword(
        call: GrpcCall<RemoveSecondPasswordRequest>,
        callback: GrpcCallback<SecondPasswordReply>,
    ) {
        const result = await this.accountService.removeSecondPassword(
            call.request.accountId >>> 0,
            call.request.password,
        );
        let status = SecondPasswordStatus.SECOND_PASSWORD_INVALID;
        switch (result) {
            case "success":
                status = SecondPasswordStatus.SECOND_PASSWORD_SUCCESS;
                break;
            case "already_set":
                status = SecondPasswordStatus.SECOND_PASSWORD_ALREADY_SET;
                break;
            case "not_set":
                status = SecondPasswordStatus.SECOND_PASSWORD_NOT_SET;
                break;
            case "locked":
                status = SecondPasswordStatus.SECOND_PASSWORD_LOCKED;
                break;
        }
        callback(null, { status });
    }
}
