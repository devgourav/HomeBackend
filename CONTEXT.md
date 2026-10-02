# Wealth Management Context

Personal wealth management, net worth tracking, portfolio aggregation, and financial asset valuation.

## Language

**Portfolio**:
The consolidated snapshot of an individual's total financial state, aggregating cash accounts, income, revolving liabilities, investment assets, loans, and historical net worth snapshots.
_Avoid_: Account bundle, user state

**Bank Account**:
A liquid cash depository account held with a financial institution having an immediate balance.
_Avoid_: Cash account, checking account

**Salary**:
Periodic earned income consisting of guaranteed base pay and discretionary bonuses.
_Avoid_: Paycheck, compensation

**Credit Card**:
A revolving credit line facility characterized by a credit limit, monthly statement generation date, and grace payment period.
_Avoid_: Card, revolving account

**Investment**:
A capital holding in a tradeable financial asset (such as an equity share or mutual fund scheme) tracked against a ticker symbol, currency, and market price.
_Avoid_: Asset, stock, holding

**Investment Transaction**:
An individual ledger entry recording an acquisition, liquidation, dividend distribution, or split on an investment asset with specific unit counts and settlement prices.
_Avoid_: Trade, stock transaction

**Loan**:
A fixed-term borrowing agreement with a lending institution defined by total principal, interest rate, monthly EMI, tenure, and remaining balance.
_Avoid_: Debt, mortgage

**Loan Transaction**:
A repayment or charge ledger entry reducing or modifying the outstanding balance of a loan, detailing principal and interest allocations.
_Avoid_: EMI repayment, debt payment

**Snapshot**:
A point-in-time financial audit recording total assets, total liabilities, net worth, and cumulative investment performance on a specific date.
_Avoid_: Net worth record, history log

**Market Quote**:
The latest unit market valuation or Net Asset Value (NAV) retrieved for an investment ticker from public financial exchanges or indices.
_Avoid_: Stock price, exchange rate
