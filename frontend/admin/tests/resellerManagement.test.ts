import test from 'node:test'
import assert from 'node:assert/strict'
import {
  getResellerDomainActionState,
  getResellerMarkupErrorKey,
  getResellerProfileActionState,
  getResellerProfileStatusKey,
} from '../src/utils/resellerManagement.ts'

test('admin reseller profile status keys map backend values', () => {
  assert.equal(getResellerProfileStatusKey('pending_review'), 'pendingReview')
  assert.equal(getResellerProfileStatusKey('active'), 'active')
  assert.equal(getResellerProfileStatusKey('rejected'), 'rejected')
  assert.equal(getResellerProfileStatusKey('disabled'), 'disabled')
  assert.equal(getResellerProfileStatusKey('other'), 'unknown')
})

test('admin reseller profile actions follow review state', () => {
  assert.deepEqual(getResellerProfileActionState('pending_review'), { canApprove: true, canReject: true, canDisable: true, canRestore: false })
  assert.deepEqual(getResellerProfileActionState('active'), { canApprove: false, canReject: false, canDisable: true, canRestore: false })
  assert.deepEqual(getResellerProfileActionState('disabled'), { canApprove: false, canReject: false, canDisable: false, canRestore: true })
})

test('admin reseller domain actions follow domain state', () => {
  assert.deepEqual(getResellerDomainActionState('pending_review'), { canApprove: true, canDisable: true })
  assert.deepEqual(getResellerDomainActionState('active'), { canApprove: false, canDisable: true })
  assert.deepEqual(getResellerDomainActionState('disabled'), { canApprove: true, canDisable: false })
})

test('admin markup validation rejects bad numbers and defaults above the cap', () => {
  const form = { supplyMarkup: '10', defaultMarkup: '5', maxMarkup: '20' }
  assert.equal(getResellerMarkupErrorKey(form), '')
  assert.equal(getResellerMarkupErrorKey({ ...form, supplyMarkup: '-1' }), 'markupInvalid')
  assert.equal(getResellerMarkupErrorKey({ ...form, supplyMarkup: 'abc' }), 'markupInvalid')
  assert.equal(getResellerMarkupErrorKey({ ...form, defaultMarkup: '21' }), 'markupRangeInvalid')
  assert.equal(getResellerMarkupErrorKey({ ...form, defaultMarkup: '21', maxMarkup: '0' }), '')
})
