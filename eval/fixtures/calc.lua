local s = 0
for i = 1, 1000 do s = (s * 31 + i) % 1000003 end
print(s)
