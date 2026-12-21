// Where a policy starts its walk over a model's targets.
export const strategies = [
  {
    id: 'failover',
    name: 'Failover',
    says: 'Starts at the first target, every time. Drain the subscription, then the paid key.',
  },
  {
    id: 'round-robin',
    name: 'Round robin',
    says: 'Starts at the next target each request. Spreads load over equal accounts.',
  },
  {
    id: 'sticky',
    name: 'Sticky',
    says: 'Starts where the session hashes to. A conversation stays on one account, so its prompt cache stays warm.',
  },
  {
    id: 'least-busy',
    name: 'Least busy',
    says: 'Starts at the target whose account has the fewest requests in flight. Spreads load over accounts with concurrency limits.',
  },
]
