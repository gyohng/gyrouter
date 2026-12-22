// lands is the target, of three, that each of eight requests in a row goes to; sessions, the
// conversation each belongs to; lasts, how long each takes. They are what its picture shows; the weights there are 3, 1 and 1.
export type Strategy = {
  id: string
  name: string
  says: string
  lands: string
  sessions?: string
  lasts?: string
}

// Where a policy starts its walk over a model's targets.
export const strategies: Strategy[] = [
  {
    id: 'failover',
    name: 'Failover',
    says: 'Starts at the first target, every time. Drain the subscription, then the paid key.',
    lands: '11111111',
  },
  {
    id: 'round-robin',
    name: 'Round robin',
    says: 'Starts at the next target each request. Spreads load over equal accounts.',
    lands: '12312312',
  },
  {
    id: 'weighted',
    name: 'Weighted',
    says: 'Round robin by the weight set beside each target: one of 3 gets three requests for every one of 1. For accounts of different sizes.',
    lands: '12131121',
  },
  {
    id: 'random',
    name: 'Random',
    says: 'Starts at any target, by chance. For clients whose requests come in a pattern that taking turns would fall in step with.',
    lands: '31132123',
  },
  {
    id: 'sticky',
    name: 'Sticky',
    says: 'Starts where the session hashes to. A conversation stays on one account, so its prompt cache stays warm.',
    lands: '22123132',
    sessions: 'aabacbca',
  },
  {
    id: 'least-busy',
    name: 'Least busy',
    says: 'Starts at the target whose account has the fewest requests in flight. Spreads load over accounts with concurrency limits.',
    lands: '12323312',
    lasts: '62131321',
  },
]
