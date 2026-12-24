/** An answer that is not what was asked for, with the words the operator reads. */
export class Refusal extends Error {
    constructor(
        message: string,
        readonly status = 400,
    ) {
        super(message);
    }
}
