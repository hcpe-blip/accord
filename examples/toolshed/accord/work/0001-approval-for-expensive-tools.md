---
title: Approval for the expensive tools
status: done
needs: [decision:0001]
covers:
  - state:loan/awaiting_approval
  - endpoint:POST /rpc/approve_loan
context: [accord/docs/borrowing-a-tool.md]
ready_by: Dana Whitfield
ready_on: 2026-10-10
---

## Goal

A request for a tool that costs more than 1,500 kr. to replace waits for a volunteer at the desk, who approves or declines it. Members can still borrow every other tool on the spot. This is what decision 0001 settled.

## Done when

- [x] A request for an expensive tool waits for approval, and any other request is approved at once.
- [x] A volunteer can approve or decline a waiting request.
- [x] The guide page "Borrowing a tool" says what happens to a request that waits.

## Out of scope

Who counts as a volunteer, and how they sign in. That stays as it is.

## Log

- 2026-10-10 Ready, by Dana Whitfield.
- 2026-10-12 Started.
- 2026-10-20 The waiting state and the approval endpoint are built. The guide page is updated.
- 2026-10-20 Ready for review.
- 2026-10-23 Done, by Dana Whitfield.
