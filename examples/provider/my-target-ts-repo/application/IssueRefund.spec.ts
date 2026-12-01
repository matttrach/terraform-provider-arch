describe("IssueRefund", () => {
    it("core_valid_refund", () => {
        const when = {"payment_id":"pay_01"};
        const then = {"expect_success":"true"};
        // Assert logic goes here
        if (then.expect_success) {
            console.log("Asserting", then.expect_success);
        }
    });
});
