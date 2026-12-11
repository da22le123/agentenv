require "digest"
puts Digest::SHA256.hexdigest("kelp-" + (1..50).reduce(:*).to_s)[0, 10]
