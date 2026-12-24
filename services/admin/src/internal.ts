import {
    credentials,
    Metadata,
    status,
    type CallOptions,
    type ClientUnaryCall,
    type ServiceError,
} from "@grpc/grpc-js";
import { InternalClient } from "@fm/shared/protobuf/generated/fminternal/internal_service";
import { Refusal } from "./refusal";

const DEADLINE_MS = 10_000;

type Unary<Request, Reply> = (
    request: Request,
    metadata: Metadata,
    options: Partial<CallOptions>,
    callback: (error: ServiceError | null, reply: Reply) => void,
) => ClientUnaryCall;

/** The internal service, through which everything is changed. */
export class Internal {
    readonly client: InternalClient;

    constructor(address: string) {
        this.client = new InternalClient(address, credentials.createInsecure());
    }

    call<Request, Reply>(method: Unary<Request, Reply>, request: Request): Promise<Reply> {
        return new Promise((done, failed) => {
            method.call(
                this.client,
                request,
                new Metadata(),
                { deadline: Date.now() + DEADLINE_MS },
                (error, reply) => {
                    if (error == null) {
                        done(reply);
                        return;
                    }
                    console.error("[internal]", error.message);
                    failed(
                        error.code === status.UNAVAILABLE
                            ? new Refusal("내부 서버에 연결할 수 없습니다.", 502)
                            : error.code === status.DEADLINE_EXCEEDED
                              ? new Refusal(
                                    "내부 서버가 답하지 않아 됐는지 알 수 없습니다. 확인한 뒤 다시 해 주세요.",
                                    504,
                                )
                              : new Refusal("내부 서버에서 처리하지 못했습니다.", 502),
                    );
                },
            );
        });
    }
}
